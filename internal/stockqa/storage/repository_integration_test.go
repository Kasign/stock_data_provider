package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	mysql "github.com/go-sql-driver/mysql"

	platformstorage "example.com/stock-analysis-flow/internal/platform/storage"
	"example.com/stock-analysis-flow/internal/stockqa"
)

func openStockQAIntegrationDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("STOCKQA_TEST_MYSQL_DSN"))
	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("SERVER_RELAY_TEST_MYSQL_DSN"))
	}
	if dsn == "" {
		t.Skip("未设置 StockQA MariaDB 测试 DSN，跳过集成测试")
	}
	config, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatalf("解析 STOCKQA_TEST_MYSQL_DSN 失败: %v", err)
	}
	if !strings.HasSuffix(strings.ToLower(config.DBName), "_test") {
		t.Fatalf("StockQA 测试数据库 %q 不安全，数据库名必须以 _test 结尾", config.DBName)
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatalf("打开 MariaDB 失败: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("连接 MariaDB 失败: %v", err)
	}
	for i, statement := range SchemaStatements() {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("初始化 StockQA Schema 失败（语句 %d）: %v", i+1, err)
		}
	}
	if err := ValidateSchema(ctx, db); err != nil {
		t.Fatalf("校验 StockQA Schema 失败: %v", err)
	}
	return db
}

func TestStockQARepositoryPersistsConversationAndMessagesByOwner(t *testing.T) {
	db := openStockQAIntegrationDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	conversationID := "conversation-" + suffix
	now := time.Now().UTC().Truncate(time.Microsecond)
	repo, err := NewRepository(db, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), "DELETE FROM stockqa_conversations WHERE conversation_id=?", conversationID)
	})

	conversation := stockqa.Conversation{
		ID: conversationID, OwnerSubject: "owner", Title: "浦发银行分析",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.CreateConversation(ctx, conversation); err != nil {
		t.Fatalf("创建会话失败: %v", err)
	}
	if _, err := repo.GetConversation(ctx, "another-owner", conversationID); !errors.Is(err, stockqa.ErrConversationNotFound) {
		t.Fatalf("其他 Owner 读取会话 = %v，期望 ErrConversationNotFound", err)
	}
	listed, err := repo.ListConversations(ctx, "owner", nil, 20)
	if err != nil || len(listed) != 1 || listed[0].ID != conversationID {
		t.Fatalf("Owner 会话列表 = %+v，错误 = %v", listed, err)
	}
	otherList, err := repo.ListConversations(ctx, "another-owner", nil, 20)
	if err != nil || len(otherList) != 0 {
		t.Fatalf("其他 Owner 会话列表 = %+v，错误 = %v", otherList, err)
	}

	first, err := repo.AppendMessage(ctx, stockqa.Message{
		ID: "message-user-" + suffix, ConversationID: conversationID, OwnerSubject: "owner",
		Role: "user", Content: "浦发银行今天怎么样？",
	})
	if err != nil {
		t.Fatalf("追加用户消息失败: %v", err)
	}
	second, err := repo.AppendMessage(ctx, stockqa.Message{
		ID: "message-assistant-" + suffix, ConversationID: conversationID, OwnerSubject: "owner",
		Role: "assistant", Content: "需要结合最新行情和风险信息判断。",
		Metadata: json.RawMessage(`{"analysis_as_of":"2026-12-23T09:00:00+08:00"}`),
	})
	if err != nil {
		t.Fatalf("追加助手消息失败: %v", err)
	}
	failed, err := repo.AppendMessage(ctx, stockqa.Message{
		ID: "message-failed-" + suffix, ConversationID: conversationID, OwnerSubject: "owner",
		Role: "assistant", Status: "failed", Content: "本轮模型调用失败，请稍后重试。",
		Metadata: json.RawMessage(`{"failure_code":"llm_unavailable"}`),
	})
	if err != nil {
		t.Fatalf("追加失败回答记录失败: %v", err)
	}
	if first.Sequence != 1 || second.Sequence != 2 || failed.Sequence != 3 || failed.Status != "failed" {
		t.Fatalf("消息序号/状态 = %d/%d/%d %s，期望 1/2/3 failed", first.Sequence, second.Sequence, failed.Sequence, failed.Status)
	}
	// 重新创建 Repository 后仍能读取同一批消息，验证历史不依赖原进程内存。
	restartedRepo, err := NewRepository(db, nil)
	if err != nil {
		t.Fatalf("重新创建 Repository 失败: %v", err)
	}
	messages, err := restartedRepo.ListMessages(ctx, "owner", conversationID, 0, 20)
	if err != nil || len(messages) != 3 || messages[0].ID != first.ID || messages[1].ID != second.ID || messages[2].ID != failed.ID {
		t.Fatalf("消息回读 = %+v，错误 = %v", messages, err)
	}
	if string(messages[1].Metadata) != string(second.Metadata) {
		t.Fatalf("消息元数据 = %s，期望 %s", messages[1].Metadata, second.Metadata)
	}
	if messages[2].Status != "failed" {
		t.Fatalf("失败回答状态 = %q，期望 failed", messages[2].Status)
	}
	incremental, err := repo.ListMessages(ctx, "owner", conversationID, 1, 20)
	if err != nil || len(incremental) != 2 || incremental[0].ID != second.ID || incremental[1].ID != failed.ID {
		t.Fatalf("增量消息回读 = %+v，错误 = %v", incremental, err)
	}
	recent, err := repo.ListRecentMessages(ctx, "owner", conversationID, 2)
	if err != nil || len(recent) != 2 || recent[0].ID != second.ID || recent[1].ID != failed.ID {
		t.Fatalf("最近消息回读 = %+v，错误 = %v", recent, err)
	}
	if _, err := repo.ListRecentMessages(ctx, "another-owner", conversationID, 2); !errors.Is(err, stockqa.ErrConversationNotFound) {
		t.Fatalf("其他 Owner 读取最近消息 = %v，期望 ErrConversationNotFound", err)
	}
	if _, err := repo.ListMessages(ctx, "another-owner", conversationID, 0, 20); !errors.Is(err, stockqa.ErrConversationNotFound) {
		t.Fatalf("其他 Owner 读取消息 = %v，期望 ErrConversationNotFound", err)
	}

	if err := repo.DeleteConversation(ctx, "another-owner", conversationID); !errors.Is(err, stockqa.ErrConversationNotFound) {
		t.Fatalf("其他 Owner 删除会话 = %v，期望 ErrConversationNotFound", err)
	}
	if err := repo.DeleteConversation(ctx, "owner", conversationID); err != nil {
		t.Fatalf("删除会话失败: %v", err)
	}
	var remaining int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM stockqa_messages WHERE conversation_id=?", conversationID).Scan(&remaining); err != nil {
		t.Fatalf("检查级联删除结果失败: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("删除会话后仍有 %d 条消息", remaining)
	}
}

func TestStockQARepositoryPaginatesConversationsWithoutOverlap(t *testing.T) {
	db := openStockQAIntegrationDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	base := time.Now().UTC().Truncate(time.Microsecond)
	repo, err := NewRepository(db, nil)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, 3)
	for index := 0; index < 3; index++ {
		id := fmt.Sprintf("conversation-page-%s-%d", suffix, index)
		ids = append(ids, id)
		value := stockqa.Conversation{
			ID: id, OwnerSubject: "owner-page-" + suffix, Title: "分页测试",
			// 相同创建时间用于验证复合游标的会话 ID 次级排序。
			CreatedAt: base,
			UpdatedAt: base,
		}
		if err := repo.CreateConversation(ctx, value); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, id := range ids {
			_, _ = db.ExecContext(context.Background(), "DELETE FROM stockqa_conversations WHERE conversation_id=?", id)
		}
	})
	first, err := repo.ListConversations(ctx, "owner-page-"+suffix, nil, 2)
	if err != nil || len(first) != 2 {
		t.Fatalf("第一页 = %+v，错误 = %v", first, err)
	}
	if first[0].ID != ids[2] || first[1].ID != ids[1] {
		t.Fatalf("相同创建时间的第一页顺序错误：%+v", first)
	}
	cursor := &stockqa.ConversationCursor{CreatedAt: first[1].CreatedAt, ID: first[1].ID}
	second, err := repo.ListConversations(ctx, "owner-page-"+suffix, cursor, 2)
	if err != nil || len(second) != 1 {
		t.Fatalf("第二页 = %+v，错误 = %v", second, err)
	}
	if second[0].ID != ids[0] {
		t.Fatalf("相同创建时间的第二页顺序错误：%+v", second)
	}
	if second[0].ID == first[0].ID || second[0].ID == first[1].ID {
		t.Fatalf("分页出现重复会话：第一页=%+v，第二页=%+v", first, second)
	}
}

func TestStockQARepositorySerializesConcurrentMessageSequence(t *testing.T) {
	db := openStockQAIntegrationDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	conversationID := "conversation-concurrent-" + suffix
	now := time.Now().UTC().Truncate(time.Microsecond)
	repo, err := NewRepository(db, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), "DELETE FROM stockqa_conversations WHERE conversation_id=?", conversationID)
	})
	if err := repo.CreateConversation(ctx, stockqa.Conversation{
		ID: conversationID, OwnerSubject: "owner", Title: "并发消息测试", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	results := make(chan stockqa.Message, 2)
	errs := make(chan error, 2)
	var workers sync.WaitGroup
	for i := 0; i < 2; i++ {
		i := i
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			value, err := repo.AppendMessage(ctx, stockqa.Message{
				ID:             fmt.Sprintf("message-concurrent-%s-%d", suffix, i),
				ConversationID: conversationID, OwnerSubject: "owner",
				Role: "user", Content: fmt.Sprintf("并发消息 %d", i),
			})
			if err != nil {
				errs <- err
				return
			}
			results <- value
		}()
	}
	close(start)
	workers.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Fatalf("并发追加消息失败: %v", err)
	}
	sequences := map[uint64]bool{}
	for value := range results {
		sequences[value.Sequence] = true
	}
	if len(sequences) != 2 || !sequences[1] || !sequences[2] {
		t.Fatalf("并发消息序号 = %v，期望连续的 1、2", sequences)
	}
}
