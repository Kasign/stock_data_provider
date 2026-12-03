package bootstrap

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	newsstorage "example.com/stock-analysis-flow/internal/news/adapters/storage"
	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	newsdomain "example.com/stock-analysis-flow/internal/news/domain"
)

func TestNewsRetentionComponentMariaDBIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// 复用 Server 现有真实 MariaDB 隔离库和 News Migration，不另建连接池或复制 SQL。
	db := openNewsResearchMariaDB(t, ctx)
	storageRepository, err := newsstorage.NewMySQLRepository(db)
	if err != nil {
		t.Fatalf("创建 News MySQL Repository 失败: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	expired := make([]newsdomain.Observation, 3)
	for index := range expired {
		expired[index] = newsdomain.Observation{
			ID:             fmt.Sprintf("server-news-retention-%d-%d", now.UnixNano(), index),
			IdempotencyKey: fmt.Sprintf("server-news-retention-key-%d-%d", now.UnixNano(), index),
			SourceID:       "server-news-retention-integration",
			Candidate: newsdomain.Candidate{
				SourceItemID: fmt.Sprintf("server-retention-source-item-%d", index),
				Title:        "到期后必须清除的候选载荷",
			},
			ObservedAt:     now.Add(-2 * time.Hour),
			RetentionUntil: now.Add(-time.Minute),
			IdentityStatus: newsdomain.ObservationUnidentified,
		}
		if err := storageRepository.WithinIdentityTransaction(ctx, func(tx newsapp.IdentityTransaction) error {
			_, appendErr := tx.AppendObservation(ctx, expired[index])
			return appendErr
		}); err != nil {
			t.Fatalf("写入到期 Observation %s 失败: %v", expired[index].ID, err)
		}
	}

	// 未到期记录作为边界样本，必须保留原始载荷。
	active := newsdomain.Observation{
		ID:             fmt.Sprintf("server-news-retention-active-%d", now.UnixNano()),
		IdempotencyKey: fmt.Sprintf("server-news-retention-active-key-%d", now.UnixNano()),
		SourceID:       "server-news-retention-integration",
		Candidate: newsdomain.Candidate{
			SourceItemID: "server-retention-active-item",
			Title:        "未到期载荷必须保留",
		},
		ObservedAt:     now.Add(-time.Minute),
		RetentionUntil: now.Add(time.Hour),
		IdentityStatus: newsdomain.ObservationUnidentified,
	}
	if err := storageRepository.WithinIdentityTransaction(ctx, func(tx newsapp.IdentityTransaction) error {
		_, appendErr := tx.AppendObservation(ctx, active)
		return appendErr
	}); err != nil {
		t.Fatalf("写入未到期 Observation 失败: %v", err)
	}

	workerRepository, err := newsmodulebootstrap.NewRepository(db)
	if err != nil {
		t.Fatalf("创建 News Bootstrap Repository 失败: %v", err)
	}
	component, err := newsmodulebootstrap.NewRetentionWorker(
		workerRepository,
		newsmodulebootstrap.RetentionConfig{Interval: time.Second, BatchSize: 2},
		nil,
	)
	if err != nil {
		t.Fatalf("构造 News Retention Worker 失败: %v", err)
	}
	// Worker 启动后立即执行一批，随后按配置周期继续清理；每批上限为 2。
	if err := component.Start(ctx); err != nil {
		t.Fatalf("启动 News Retention Worker 失败: %v", err)
	}
	defer func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer stopCancel()
		if err := component.Stop(stopCtx); err != nil {
			t.Errorf("停止 News Retention Worker 失败: %v", err)
		}
	}()
	waitForNewsRetentionPurged(t, ctx, db, expired, 2)
	assertNewsRetentionMariaDBState(t, ctx, db, expired, active, 2)
	waitForNewsRetentionPurged(t, ctx, db, expired, 3)
	assertNewsRetentionMariaDBState(t, ctx, db, expired, active, 3)
}

func assertNewsRetentionMariaDBState(
	t *testing.T,
	ctx context.Context,
	db *sql.DB,
	expired []newsdomain.Observation,
	active newsdomain.Observation,
	wantPurged int,
) {
	t.Helper()

	purged := 0
	for _, observation := range expired {
		var candidateJSON []byte
		var purgedAt sql.NullTime
		if err := db.QueryRowContext(ctx,
			"SELECT candidate_json, payload_purged_at FROM news_observations WHERE observation_id = ?",
			observation.ID,
		).Scan(&candidateJSON, &purgedAt); err != nil {
			t.Fatalf("读取到期 Observation %s 失败: %v", observation.ID, err)
		}
		if purgedAt.Valid {
			purged++
			var candidate newsdomain.Candidate
			if err := json.Unmarshal(candidateJSON, &candidate); err != nil {
				t.Fatalf("解析已清理候选载荷失败: %v", err)
			}
			if candidate.Title != "" {
				t.Fatalf("到期载荷未清除: observation=%s title=%q", observation.ID, candidate.Title)
			}
		} else {
			var candidate newsdomain.Candidate
			if err := json.Unmarshal(candidateJSON, &candidate); err != nil {
				t.Fatalf("解析待清理候选载荷失败: %v", err)
			}
			if candidate.Title == "" {
				t.Fatalf("未清理记录的候选载荷意外丢失: observation=%s", observation.ID)
			}
		}
	}
	if purged != wantPurged {
		t.Fatalf("已清理 Observation 数量 = %d，期望 %d", purged, wantPurged)
	}

	var activePayload []byte
	var activePurgedAt sql.NullTime
	if err := db.QueryRowContext(ctx,
		"SELECT candidate_json, payload_purged_at FROM news_observations WHERE observation_id = ?",
		active.ID,
	).Scan(&activePayload, &activePurgedAt); err != nil {
		t.Fatalf("读取未到期 Observation 失败: %v", err)
	}
	var activeCandidate newsdomain.Candidate
	if err := json.Unmarshal(activePayload, &activeCandidate); err != nil {
		t.Fatalf("解析未到期候选载荷失败: %v", err)
	}
	if activePurgedAt.Valid || activeCandidate.Title != active.Candidate.Title {
		t.Fatalf("未到期记录被错误清理: purged_at=%+v title=%q", activePurgedAt, activeCandidate.Title)
	}
}

func waitForNewsRetentionPurged(t *testing.T, ctx context.Context, db *sql.DB, expired []newsdomain.Observation, want int) {
	t.Helper()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	timeout := time.NewTimer(4 * time.Second)
	defer timeout.Stop()
	for {
		purged := 0
		for _, observation := range expired {
			var purgedAt sql.NullTime
			if err := db.QueryRowContext(ctx, "SELECT payload_purged_at FROM news_observations WHERE observation_id = ?", observation.ID).Scan(&purgedAt); err != nil {
				t.Fatalf("读取清理状态失败: %v", err)
			}
			if purgedAt.Valid {
				purged++
			}
		}
		if purged >= want {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("等待 News Retention Worker 清理到 %d 条超时: %v", want, ctx.Err())
		case <-timeout.C:
			t.Fatalf("等待 News Retention Worker 清理到 %d 条超时，当前 %d 条", want, purged)
		case <-tick.C:
		}
	}
}
