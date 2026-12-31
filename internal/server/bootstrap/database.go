package bootstrap

import (
	"context"
	"database/sql"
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
const schemaInitializationTimeout = 2 * time.Minute

func bootstrapDatabase(ctx context.Context, cfg mysqlredis.Config) (*sql.DB, error) {
	if ctx == nil {
		return nil, errors.New("database bootstrap context is required")
	}
	initCtx, cancel := context.WithTimeout(ctx, schemaInitializationTimeout)
	defer cancel()

	db, err := serverresources.OpenSQL(initCtx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open MariaDB for schema initialization: %w", err)
	}
	if err := initializeDatabaseSchema(initCtx, db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return db, nil
}

// initializeDatabaseSchema 初始化并校验当前完整结构。集成测试复用同一入口，
// 避免测试自行拼接一套与生产不一致的 Schema 初始化顺序。
func initializeDatabaseSchema(ctx context.Context, db *sql.DB) error {
	if ctx == nil || db == nil {
		return errors.New("database schema initialization requires context and database")
	}

	// 多个 Worker 可能同时启动并连接同一个数据库。MariaDB 的 CREATE TABLE IF NOT EXISTS
	// 仍可能在并发 DDL 时发生元数据锁死锁，因此先用数据库级 advisory lock 串行化初始化。
	lockConn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire database connection for schema initialization lock: %w", err)
	}
	var lockName string
	if err := lockConn.QueryRowContext(ctx,
		"SELECT CONCAT('sdp_schema_', LEFT(SHA2(DATABASE(), 256), 48))",
	).Scan(&lockName); err != nil {
		_ = lockConn.Close()
		return fmt.Errorf("resolve database schema initialization lock name: %w", err)
	}
	var acquired sql.NullInt64
	if err := lockConn.QueryRowContext(ctx, "SELECT GET_LOCK(?, 120)", lockName).Scan(&acquired); err != nil {
		_ = lockConn.Close()
		return fmt.Errorf("acquire database schema initialization lock: %w", err)
	}
	if !acquired.Valid || acquired.Int64 != 1 {
		_ = lockConn.Close()
		return fmt.Errorf("database schema initialization lock was not acquired: %s", lockName)
	}
	releaseLock := func() error {
		unlockCtx, unlockCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer unlockCancel()
		var released sql.NullInt64
		unlockErr := lockConn.QueryRowContext(unlockCtx, "SELECT RELEASE_LOCK(?)", lockName).Scan(&released)
		closeErr := lockConn.Close()
		if unlockErr != nil {
			return errors.Join(fmt.Errorf("release database schema initialization lock: %w", unlockErr), closeErr)
		}
		if !released.Valid || released.Int64 != 1 {
			return errors.Join(fmt.Errorf("database schema initialization lock was not released: %s", lockName), closeErr)
		}
		return closeErr
	}
	defer func() {
		if lockConn != nil {
			_ = releaseLock()
		}
	}()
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
			return fmt.Errorf("%s schema statements are empty", group.name)
		}
		for i, statement := range group.statements {
			if strings.TrimSpace(statement) == "" {
				return fmt.Errorf("%s schema statement %d is empty", group.name, i+1)
			}
			if _, err := lockConn.ExecContext(ctx, statement); err != nil {
				return errors.Join(fmt.Errorf("initialize %s schema statement %d: %w", group.name, i+1, err), releaseLock())
			}
			statementCount++
		}
	}
	if err := releaseLock(); err != nil {
		return err
	}
	lockConn = nil
	if err := marketdatabootstrap.ValidateSchema(ctx, db); err != nil {
		return fmt.Errorf("validate final MarketData schema: %w", err)
	}
	if err := newsmodulebootstrap.ValidateSchema(ctx, db); err != nil {
		return fmt.Errorf("validate final News schema: %w", err)
	}
	if err := researchbootstrap.ValidateSchema(ctx, db); err != nil {
		return fmt.Errorf("validate final Research schema: %w", err)
	}
	if err := quantbootstrap.ValidateSchema(ctx, db); err != nil {
		return fmt.Errorf("validate final Quant schema: %w", err)
	}
	if err := researchflowbootstrap.ValidateSchema(ctx, db); err != nil {
		return fmt.Errorf("validate final Researchflow schema: %w", err)
	}
	if err := stockqabootstrap.ValidateSchema(ctx, db); err != nil {
		return fmt.Errorf("validate final StockQA schema: %w", err)
	}
	slog.Info("database schema initialization completed", "modules", len(groups), "statements", statementCount)
	return nil
}
