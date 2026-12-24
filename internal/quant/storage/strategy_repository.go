// Package storage 实现 Quant 策略定义的 MariaDB 持久化。
package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"example.com/stock-analysis-flow/internal/quant/research/strategy"
)

var (
	ErrInvalidStrategyRepository = errors.New("invalid Quant strategy repository")
	ErrCorruptStrategyDefinition = errors.New("stored Quant strategy definition is corrupt")
)

// MySQLStrategyRepository 只负责策略定义和不可变版本，不读取或写入 Quant 计算结果。
type MySQLStrategyRepository struct {
	db *sql.DB
}

// NewMySQLStrategyRepository 创建 Quant 策略 MariaDB 仓库。
func NewMySQLStrategyRepository(db *sql.DB) (*MySQLStrategyRepository, error) {
	if db == nil {
		return nil, ErrInvalidStrategyRepository
	}
	return &MySQLStrategyRepository{db: db}, nil
}

var _ strategy.Repository = (*MySQLStrategyRepository)(nil)

// Create 在一个事务中创建策略主记录和第一个版本，避免出现没有初始版本的空策略。
func (repository *MySQLStrategyRepository) Create(
	ctx context.Context, ref string, definition strategy.Definition, createdAt time.Time,
) (strategy.Version, error) {
	if err := repository.validateWrite(ctx, ref, definition, createdAt); err != nil {
		return strategy.Version{}, err
	}
	tx, err := repository.db.BeginTx(ctx, nil)
	if err != nil {
		return strategy.Version{}, fmt.Errorf("begin Quant strategy creation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `INSERT INTO quant_strategies
		(strategy_ref, current_version, created_at, updated_at)
		VALUES (?, 1, ?, ?)`, ref, createdAt.UTC(), createdAt.UTC()); err != nil {
		return strategy.Version{}, fmt.Errorf("insert Quant strategy: %w", err)
	}
	version := strategy.Version{
		StrategyRef: ref, Number: 1, CreatedAt: createdAt.UTC(), Definition: cloneDefinition(definition),
	}
	if err := insertStrategyVersion(ctx, tx, version); err != nil {
		return strategy.Version{}, err
	}
	if err := tx.Commit(); err != nil {
		return strategy.Version{}, fmt.Errorf("commit Quant strategy creation: %w", err)
	}
	return version, nil
}

// AppendVersion 锁定策略主记录后检查 expectedVersion，再追加下一版本。
// 版本号比较和写入在同一事务中，避免两个编辑请求互相覆盖或产生相同版本号。
func (repository *MySQLStrategyRepository) AppendVersion(
	ctx context.Context, ref string, expectedVersion uint64, definition strategy.Definition, createdAt time.Time,
) (strategy.Version, error) {
	if err := repository.validateWrite(ctx, ref, definition, createdAt); err != nil {
		return strategy.Version{}, err
	}
	if expectedVersion == 0 || expectedVersion == ^uint64(0) {
		return strategy.Version{}, strategy.ErrVersionConflict
	}
	tx, err := repository.db.BeginTx(ctx, nil)
	if err != nil {
		return strategy.Version{}, fmt.Errorf("begin Quant strategy version append: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var current uint64
	if err := tx.QueryRowContext(ctx,
		"SELECT current_version FROM quant_strategies WHERE strategy_ref = ? FOR UPDATE", ref,
	).Scan(&current); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return strategy.Version{}, strategy.ErrNotFound
		}
		return strategy.Version{}, fmt.Errorf("lock Quant strategy head: %w", err)
	}
	if current != expectedVersion {
		return strategy.Version{}, strategy.ErrVersionConflict
	}
	version := strategy.Version{
		StrategyRef: ref, Number: current + 1, CreatedAt: createdAt.UTC(), Definition: cloneDefinition(definition),
	}
	if err := insertStrategyVersion(ctx, tx, version); err != nil {
		return strategy.Version{}, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE quant_strategies
		SET current_version = ?, updated_at = ?
		WHERE strategy_ref = ? AND current_version = ?`,
		version.Number, createdAt.UTC(), ref, expectedVersion)
	if err != nil {
		return strategy.Version{}, fmt.Errorf("advance Quant strategy head: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return strategy.Version{}, fmt.Errorf("inspect Quant strategy head update: %w", err)
	}
	if affected != 1 {
		return strategy.Version{}, strategy.ErrVersionConflict
	}
	if err := tx.Commit(); err != nil {
		return strategy.Version{}, fmt.Errorf("commit Quant strategy version: %w", err)
	}
	return version, nil
}

// Get 读取策略当前版本；如果主记录没有对应版本，读取会失败而不是返回空定义。
func (repository *MySQLStrategyRepository) Get(ctx context.Context, ref string) (strategy.Strategy, error) {
	if repository == nil || repository.db == nil || ctx == nil || strategy.ValidateReference(ref) != nil {
		return strategy.Strategy{}, ErrInvalidStrategyRepository
	}
	row := repository.db.QueryRowContext(ctx, strategyHeadQuery+" WHERE s.strategy_ref = ?", ref)
	value, err := scanStrategy(row)
	if errors.Is(err, sql.ErrNoRows) {
		return strategy.Strategy{}, strategy.ErrNotFound
	}
	if err != nil {
		return strategy.Strategy{}, fmt.Errorf("read Quant strategy: %w", err)
	}
	return value, nil
}

// GetVersion 读取指定历史版本，不修改当前版本指针。
func (repository *MySQLStrategyRepository) GetVersion(
	ctx context.Context, ref string, number uint64,
) (strategy.Version, error) {
	if repository == nil || repository.db == nil || ctx == nil ||
		strategy.ValidateReference(ref) != nil || number == 0 {
		return strategy.Version{}, ErrInvalidStrategyRepository
	}
	value, err := scanVersion(repository.db.QueryRowContext(ctx, strategyVersionQuery+
		" WHERE strategy_ref = ? AND version_number = ?", ref, number))
	if errors.Is(err, sql.ErrNoRows) {
		return strategy.Version{}, strategy.ErrNotFound
	}
	if err != nil {
		return strategy.Version{}, fmt.Errorf("read Quant strategy version: %w", err)
	}
	return value, nil
}

// List 按创建时间和策略引用倒序分页读取当前策略定义。
func (repository *MySQLStrategyRepository) List(
	ctx context.Context, before *strategy.Cursor, limit int,
) ([]strategy.Strategy, error) {
	if repository == nil || repository.db == nil || ctx == nil || limit < 1 || limit > 50 {
		return nil, ErrInvalidStrategyRepository
	}
	query := strategyHeadQuery
	args := make([]any, 0, 4)
	if before != nil {
		if before.CreatedAt.IsZero() || strategy.ValidateReference(before.StrategyRef) != nil {
			return nil, ErrInvalidStrategyRepository
		}
		if _, offset := before.CreatedAt.Zone(); offset != 0 {
			return nil, ErrInvalidStrategyRepository
		}
		createdAt := before.CreatedAt.UTC()
		query += " WHERE (s.created_at < ? OR (s.created_at = ? AND s.strategy_ref < ?))"
		args = append(args, createdAt, createdAt, before.StrategyRef)
	}
	query += " ORDER BY s.created_at DESC, s.strategy_ref DESC LIMIT ?"
	args = append(args, limit)
	rows, err := repository.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list Quant strategies: %w", err)
	}
	defer rows.Close()
	items := make([]strategy.Strategy, 0, limit)
	for rows.Next() {
		item, err := scanStrategy(rows)
		if err != nil {
			return nil, fmt.Errorf("scan Quant strategy: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate Quant strategies: %w", err)
	}
	return items, nil
}

func (repository *MySQLStrategyRepository) validateWrite(
	ctx context.Context, ref string, definition strategy.Definition, createdAt time.Time,
) error {
	if repository == nil || repository.db == nil || ctx == nil {
		return ErrInvalidStrategyRepository
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := strategy.ValidateReference(ref); err != nil {
		return err
	}
	if err := definition.Validate(); err != nil {
		return err
	}
	if createdAt.IsZero() || createdAt.Location() != time.UTC {
		return ErrInvalidStrategyRepository
	}
	return nil
}

func insertStrategyVersion(ctx context.Context, tx *sql.Tx, version strategy.Version) error {
	definition := version.Definition
	_, err := tx.ExecContext(ctx, `INSERT INTO quant_strategy_versions
		(strategy_ref, version_number, name, description, rule_set_version, algorithm_version,
		 rules_json, parameter_schema_json, default_parameters_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		version.StrategyRef, version.Number, definition.Name, definition.Description,
		definition.RuleSetVersion, definition.AlgorithmVersion, []byte(definition.Rules),
		[]byte(definition.ParameterSchema), []byte(definition.DefaultParameters), version.CreatedAt.UTC())
	if err != nil {
		return fmt.Errorf("insert immutable Quant strategy version: %w", err)
	}
	return nil
}

const strategyHeadQuery = `SELECT s.strategy_ref, s.current_version, s.created_at, s.updated_at,
	v.name, v.description, v.rule_set_version, v.algorithm_version,
	v.rules_json, v.parameter_schema_json, v.default_parameters_json
	FROM quant_strategies s
	JOIN quant_strategy_versions v
	  ON v.strategy_ref = s.strategy_ref AND v.version_number = s.current_version`

const strategyVersionQuery = `SELECT strategy_ref, version_number, created_at,
	name, description, rule_set_version, algorithm_version,
	rules_json, parameter_schema_json, default_parameters_json
	FROM quant_strategy_versions`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanStrategy(row rowScanner) (strategy.Strategy, error) {
	var value strategy.Strategy
	var definition strategy.Definition
	var rules, schema, defaults []byte
	err := row.Scan(&value.Ref, &value.CurrentVersion, &value.CreatedAt, &value.UpdatedAt,
		&definition.Name, &definition.Description, &definition.RuleSetVersion, &definition.AlgorithmVersion,
		&rules, &schema, &defaults)
	if err != nil {
		return strategy.Strategy{}, err
	}
	definition.Rules = append([]byte(nil), rules...)
	definition.ParameterSchema = append([]byte(nil), schema...)
	definition.DefaultParameters = append([]byte(nil), defaults...)
	if err := definition.Validate(); err != nil {
		return strategy.Strategy{}, errors.Join(ErrCorruptStrategyDefinition, err)
	}
	value.Definition = definition
	value.CreatedAt = value.CreatedAt.UTC()
	value.UpdatedAt = value.UpdatedAt.UTC()
	return value, nil
}

func scanVersion(row rowScanner) (strategy.Version, error) {
	var value strategy.Version
	var definition strategy.Definition
	var rules, schema, defaults []byte
	err := row.Scan(&value.StrategyRef, &value.Number, &value.CreatedAt,
		&definition.Name, &definition.Description, &definition.RuleSetVersion, &definition.AlgorithmVersion,
		&rules, &schema, &defaults)
	if err != nil {
		return strategy.Version{}, err
	}
	definition.Rules = append([]byte(nil), rules...)
	definition.ParameterSchema = append([]byte(nil), schema...)
	definition.DefaultParameters = append([]byte(nil), defaults...)
	if err := definition.Validate(); err != nil {
		return strategy.Version{}, errors.Join(ErrCorruptStrategyDefinition, err)
	}
	value.Definition = definition
	value.CreatedAt = value.CreatedAt.UTC()
	return value, nil
}

func cloneDefinition(source strategy.Definition) strategy.Definition {
	cloned := source
	cloned.Rules = append([]byte(nil), source.Rules...)
	cloned.ParameterSchema = append([]byte(nil), source.ParameterSchema...)
	cloned.DefaultParameters = append([]byte(nil), source.DefaultParameters...)
	return cloned
}
