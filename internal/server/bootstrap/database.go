package bootstrap

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/adapters/storage/mysqlredis"
	marketdatabootstrap "example.com/stock-analysis-flow/internal/marketdata/bootstrap"
	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	notificationbootstrap "example.com/stock-analysis-flow/internal/notification/bootstrap"
	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
	quantbootstrap "example.com/stock-analysis-flow/internal/quant/bootstrap"
	researchbootstrap "example.com/stock-analysis-flow/internal/research/bootstrap"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	serverresources "example.com/stock-analysis-flow/internal/server/resources"
	serversecurity "example.com/stock-analysis-flow/internal/server/security"
	stockqabootstrap "example.com/stock-analysis-flow/internal/stockqa/bootstrap"
)

type schemaDefinition struct {
	name       string
	statements []string
}

// bootstrapDatabase 是 Server 唯一的数据库初始化入口。
// 每次启动都直接确保当前表结构存在，不记录 Migration 版本或维护历史迁移。
// MariaDB 的 DDL 不支持完整事务回滚，因此按模块顺序执行，失败时停止启动并保留明确错误。
const schemaInitializationTimeout = 2 * time.Minute

func bootstrapDatabase(ctx context.Context, cfg mysqlredis.Config) (*sql.DB, error) {
	if ctx == nil {
		return nil, errors.New("database bootstrap context and timeout are required")
	}
	initCtx, cancel := context.WithTimeout(ctx, schemaInitializationTimeout)
	defer cancel()

	db, err := serverresources.OpenSQL(initCtx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open MariaDB for schema initialization: %w", err)
	}
	groups := []schemaDefinition{
		{name: "MarketData", statements: marketdatabootstrap.SchemaStatements()},
		{name: "News", statements: newsmodulebootstrap.SchemaStatements()},
		{name: "Notification", statements: notificationbootstrap.SchemaStatements()},
		{name: "Research", statements: researchbootstrap.SchemaStatements()},
		{name: "Researchflow", statements: researchflowbootstrap.SchemaStatements()},
		{name: "Quant", statements: quantbootstrap.SchemaStatements()},
		{name: "StockQA", statements: stockqabootstrap.SchemaStatements()},
		{name: "Platform Security", statements: platformsecurity.OwnerCredentialSchemaStatements()},
		{name: "Server Security", statements: serversecurity.SecurityAuditSchemaStatements()},
	}
	statementCount := 0
	for _, group := range groups {
		if len(group.statements) == 0 {
			return nil, errors.Join(fmt.Errorf("%s schema statements are empty", group.name), db.Close())
		}
		for i, statement := range group.statements {
			if strings.TrimSpace(statement) == "" {
				return nil, errors.Join(fmt.Errorf("%s schema statement %d is empty", group.name, i+1), db.Close())
			}
			if _, err := db.ExecContext(initCtx, statement); err != nil {
				return nil, errors.Join(fmt.Errorf("initialize %s schema statement %d: %w", group.name, i+1, err), db.Close())
			}
			statementCount++
		}
	}
	if err := marketdatabootstrap.ValidateSchema(initCtx, db); err != nil {
		return nil, errors.Join(fmt.Errorf("validate final MarketData schema: %w", err), db.Close())
	}
	if err := newsmodulebootstrap.ValidateSchema(initCtx, db); err != nil {
		return nil, errors.Join(fmt.Errorf("validate final News schema: %w", err), db.Close())
	}
	if err := researchbootstrap.ValidateSchema(initCtx, db); err != nil {
		return nil, errors.Join(fmt.Errorf("validate final Research schema: %w", err), db.Close())
	}
	if err := quantbootstrap.ValidateSchema(initCtx, db); err != nil {
		return nil, errors.Join(fmt.Errorf("validate final Quant schema: %w", err), db.Close())
	}
	if err := researchflowbootstrap.ValidateSchema(initCtx, db); err != nil {
		return nil, errors.Join(fmt.Errorf("validate final Researchflow schema: %w", err), db.Close())
	}
	if err := stockqabootstrap.ValidateSchema(initCtx, db); err != nil {
		return nil, errors.Join(fmt.Errorf("validate final StockQA schema: %w", err), db.Close())
	}
	slog.Info("database schema initialization completed", "modules", len(groups), "statements", statementCount)
	return db, nil
}
