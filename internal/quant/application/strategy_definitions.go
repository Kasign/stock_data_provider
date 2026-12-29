package application

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"example.com/stock-analysis-flow/internal/quant/research/strategy"
)

var ErrStrategyDefinitionsUnavailable = errors.New("Quant strategy definitions are unavailable")

type StrategyDefinitionsService struct {
	repository strategy.Repository
	now        func() time.Time
}

func NewStrategyDefinitionsService(repository strategy.Repository, now func() time.Time) (*StrategyDefinitionsService, error) {
	if repository == nil || now == nil {
		return nil, ErrStrategyDefinitionsUnavailable
	}
	return &StrategyDefinitionsService{repository: repository, now: now}, nil
}

func (service *StrategyDefinitionsService) Create(ctx context.Context, definition strategy.Definition) (strategy.Strategy, error) {
	if service == nil || service.repository == nil || service.now == nil || ctx == nil {
		return strategy.Strategy{}, ErrStrategyDefinitionsUnavailable
	}
	if err := ctx.Err(); err != nil {
		return strategy.Strategy{}, err
	}
	if err := definition.Validate(); err != nil {
		return strategy.Strategy{}, err
	}
	ref, err := newStrategyReference()
	if err != nil {
		return strategy.Strategy{}, fmt.Errorf("generate Quant strategy reference: %w", err)
	}
	createdAt := service.now().UTC()
	if createdAt.IsZero() {
		return strategy.Strategy{}, ErrStrategyDefinitionsUnavailable
	}
	return service.repository.Create(ctx, ref, definition, createdAt)
}

func (service *StrategyDefinitionsService) Update(ctx context.Context, ref string, definition strategy.Definition) (strategy.Strategy, error) {
	if service == nil || service.repository == nil || service.now == nil || ctx == nil {
		return strategy.Strategy{}, ErrStrategyDefinitionsUnavailable
	}
	if err := ctx.Err(); err != nil {
		return strategy.Strategy{}, err
	}
	if err := strategy.ValidateReference(ref); err != nil {
		return strategy.Strategy{}, err
	}
	if err := definition.Validate(); err != nil {
		return strategy.Strategy{}, err
	}
	updatedAt := service.now().UTC()
	if updatedAt.IsZero() {
		return strategy.Strategy{}, ErrStrategyDefinitionsUnavailable
	}
	return service.repository.Update(ctx, ref, definition, updatedAt)
}

func (service *StrategyDefinitionsService) Get(ctx context.Context, ref string) (strategy.Strategy, error) {
	if service == nil || service.repository == nil || ctx == nil {
		return strategy.Strategy{}, ErrStrategyDefinitionsUnavailable
	}
	if err := strategy.ValidateReference(ref); err != nil {
		return strategy.Strategy{}, err
	}
	return service.repository.Get(ctx, ref)
}

func (service *StrategyDefinitionsService) List(ctx context.Context, before *strategy.Cursor, limit int) ([]strategy.Strategy, error) {
	if service == nil || service.repository == nil || ctx == nil || limit < 1 || limit > 51 {
		return nil, ErrStrategyDefinitionsUnavailable
	}
	if before != nil && (before.CreatedAt.IsZero() || strategy.ValidateReference(before.StrategyRef) != nil) {
		return nil, strategy.ErrInvalidReference
	}
	return service.repository.List(ctx, before, limit)
}


// GetVersion 仅为尚未完成改造的内部调用提供当前定义；仓库不再保存历史版本。
func (service *StrategyDefinitionsService) GetVersion(ctx context.Context, ref string, number uint64) (strategy.Version, error) {
	if number != 1 { return strategy.Version{}, strategy.ErrNotFound }
	value, err := service.Get(ctx, ref)
	if err != nil { return strategy.Version{}, err }
	return strategy.Version{StrategyRef: value.Ref, Number: 1, CreatedAt: value.CreatedAt, Definition: value.Definition}, nil
}

func newStrategyReference() (string, error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	return "strategy_" + hex.EncodeToString(random[:]), nil
}
