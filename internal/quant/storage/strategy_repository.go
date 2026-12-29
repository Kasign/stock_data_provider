// Package storage 实现 Quant 当前策略定义的 MariaDB 持久化。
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
	ErrCorruptStrategyDefinition = strategy.ErrCorruptStoredDefinition
)

type MySQLStrategyRepository struct{ db *sql.DB }

func NewMySQLStrategyRepository(db *sql.DB) (*MySQLStrategyRepository, error) {
	if db == nil {
		return nil, ErrInvalidStrategyRepository
	}
	return &MySQLStrategyRepository{db: db}, nil
}

var _ strategy.Repository = (*MySQLStrategyRepository)(nil)

func (repository *MySQLStrategyRepository) Create(ctx context.Context, ref string, definition strategy.Definition, createdAt time.Time) (strategy.Strategy, error) {
	if err := repository.validateWrite(ctx, ref, definition, createdAt); err != nil {
		return strategy.Strategy{}, err
	}
	_, err := repository.db.ExecContext(ctx, `INSERT INTO quant_strategies
		(strategy_ref, name, description, rule_set_version, algorithm_version, rules_json,
		 parameter_schema_json, default_parameters_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ref, definition.Name, definition.Description, definition.RuleSetVersion, definition.AlgorithmVersion,
		[]byte(definition.Rules), []byte(definition.ParameterSchema), []byte(definition.DefaultParameters),
		createdAt.UTC(), createdAt.UTC())
	if err != nil {
		return strategy.Strategy{}, fmt.Errorf("insert Quant strategy: %w", err)
	}
	return strategy.Strategy{Ref: ref, CreatedAt: createdAt.UTC(), UpdatedAt: createdAt.UTC(), Definition: cloneDefinition(definition)}, nil
}

func (repository *MySQLStrategyRepository) Update(ctx context.Context, ref string, definition strategy.Definition, updatedAt time.Time) (strategy.Strategy, error) {
	if err := repository.validateWrite(ctx, ref, definition, updatedAt); err != nil {
		return strategy.Strategy{}, err
	}
	_, err := repository.db.ExecContext(ctx, `UPDATE quant_strategies SET
		name = ?, description = ?, rule_set_version = ?, algorithm_version = ?, rules_json = ?,
		parameter_schema_json = ?, default_parameters_json = ?, updated_at = ?
		WHERE strategy_ref = ?`,
		definition.Name, definition.Description, definition.RuleSetVersion, definition.AlgorithmVersion,
		[]byte(definition.Rules), []byte(definition.ParameterSchema), []byte(definition.DefaultParameters),
		updatedAt.UTC(), ref)
	if err != nil {
		return strategy.Strategy{}, fmt.Errorf("update Quant strategy: %w", err)
	}
	value, err := repository.Get(ctx, ref)
	if errors.Is(err, strategy.ErrNotFound) {
		return strategy.Strategy{}, strategy.ErrNotFound
	}
	if err != nil {
		return strategy.Strategy{}, err
	}
	return value, nil
}

func (repository *MySQLStrategyRepository) Get(ctx context.Context, ref string) (strategy.Strategy, error) {
	if repository == nil || repository.db == nil || ctx == nil || strategy.ValidateReference(ref) != nil {
		return strategy.Strategy{}, ErrInvalidStrategyRepository
	}
	value, err := scanStrategy(repository.db.QueryRowContext(ctx, strategyQuery+" WHERE strategy_ref = ?", ref))
	if errors.Is(err, sql.ErrNoRows) {
		return strategy.Strategy{}, strategy.ErrNotFound
	}
	if err != nil {
		return strategy.Strategy{}, fmt.Errorf("read Quant strategy: %w", err)
	}
	return value, nil
}

func (repository *MySQLStrategyRepository) List(ctx context.Context, before *strategy.Cursor, limit int) ([]strategy.Strategy, error) {
	if repository == nil || repository.db == nil || ctx == nil || limit < 1 || limit > 51 {
		return nil, ErrInvalidStrategyRepository
	}
	query := strategyQuery
	args := make([]any, 0, 4)
	if before != nil {
		if before.CreatedAt.IsZero() || strategy.ValidateReference(before.StrategyRef) != nil {
			return nil, ErrInvalidStrategyRepository
		}
		if _, offset := before.CreatedAt.Zone(); offset != 0 {
			return nil, ErrInvalidStrategyRepository
		}
		createdAt := before.CreatedAt.UTC()
		query += " WHERE (created_at < ? OR (created_at = ? AND strategy_ref < ?))"
		args = append(args, createdAt, createdAt, before.StrategyRef)
	}
	query += " ORDER BY created_at DESC, strategy_ref DESC LIMIT ?"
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

func (repository *MySQLStrategyRepository) validateWrite(ctx context.Context, ref string, definition strategy.Definition, at time.Time) error {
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
	if at.IsZero() || at.Location() != time.UTC {
		return ErrInvalidStrategyRepository
	}
	return nil
}

const strategyQuery = `SELECT strategy_ref, created_at, updated_at, name, description,
	rule_set_version, algorithm_version, rules_json, parameter_schema_json, default_parameters_json
	FROM quant_strategies`

type rowScanner interface { Scan(dest ...any) error }

func scanStrategy(row rowScanner) (strategy.Strategy, error) {
	var value strategy.Strategy
	var definition strategy.Definition
	var rules, schema, defaults []byte
	err := row.Scan(&value.Ref, &value.CreatedAt, &value.UpdatedAt, &definition.Name, &definition.Description,
		&definition.RuleSetVersion, &definition.AlgorithmVersion, &rules, &schema, &defaults)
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

func cloneDefinition(source strategy.Definition) strategy.Definition {
	cloned := source
	cloned.Rules = append([]byte(nil), source.Rules...)
	cloned.ParameterSchema = append([]byte(nil), source.ParameterSchema...)
	cloned.DefaultParameters = append([]byte(nil), source.DefaultParameters...)
	return cloned
}
