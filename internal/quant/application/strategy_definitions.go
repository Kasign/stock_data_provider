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

// StrategyDefinitionsService 是策略定义的应用入口。
// 它负责生成稳定引用、固定创建时间并调用 Quant 自己的 Repository；
// 规则计算不在这里执行，避免把存储操作和未来的 Evaluator 混在一起。
type StrategyDefinitionsService struct {
	repository strategy.Repository
	now        func() time.Time
}

// NewStrategyDefinitionsService 创建策略定义服务，并注入持久化端口和可信时钟。
func NewStrategyDefinitionsService(
	repository strategy.Repository, now func() time.Time,
) (*StrategyDefinitionsService, error) {
	if repository == nil || now == nil {
		return nil, ErrStrategyDefinitionsUnavailable
	}
	return &StrategyDefinitionsService{repository: repository, now: now}, nil
}

// Create 创建策略及其第一个不可变版本。策略引用由服务端生成，调用方不能指定他人的引用。
func (service *StrategyDefinitionsService) Create(
	ctx context.Context, definition strategy.Definition,
) (strategy.Version, error) {
	if service == nil || service.repository == nil || service.now == nil || ctx == nil {
		return strategy.Version{}, ErrStrategyDefinitionsUnavailable
	}
	if err := ctx.Err(); err != nil {
		return strategy.Version{}, err
	}
	if err := definition.Validate(); err != nil {
		return strategy.Version{}, err
	}
	ref, err := newStrategyReference()
	if err != nil {
		return strategy.Version{}, fmt.Errorf("generate Quant strategy reference: %w", err)
	}
	createdAt := service.now().UTC()
	if createdAt.IsZero() {
		return strategy.Version{}, ErrStrategyDefinitionsUnavailable
	}
	return service.repository.Create(ctx, ref, definition, createdAt)
}

// AppendVersion 基于调用方读取到的版本号追加新版本；版本过期时由 Repository 返回冲突。
func (service *StrategyDefinitionsService) AppendVersion(
	ctx context.Context, ref string, expectedVersion uint64, definition strategy.Definition,
) (strategy.Version, error) {
	if service == nil || service.repository == nil || service.now == nil || ctx == nil {
		return strategy.Version{}, ErrStrategyDefinitionsUnavailable
	}
	if err := ctx.Err(); err != nil {
		return strategy.Version{}, err
	}
	if err := strategy.ValidateReference(ref); err != nil {
		return strategy.Version{}, err
	}
	if expectedVersion == 0 {
		return strategy.Version{}, strategy.ErrVersionConflict
	}
	if err := definition.Validate(); err != nil {
		return strategy.Version{}, err
	}
	createdAt := service.now().UTC()
	if createdAt.IsZero() {
		return strategy.Version{}, ErrStrategyDefinitionsUnavailable
	}
	return service.repository.AppendVersion(ctx, ref, expectedVersion, definition, createdAt)
}

// Get 返回策略当前版本，供重新打开应用时恢复服务端定义。
func (service *StrategyDefinitionsService) Get(ctx context.Context, ref string) (strategy.Strategy, error) {
	if service == nil || service.repository == nil || ctx == nil {
		return strategy.Strategy{}, ErrStrategyDefinitionsUnavailable
	}
	if err := strategy.ValidateReference(ref); err != nil {
		return strategy.Strategy{}, err
	}
	return service.repository.Get(ctx, ref)
}

// GetVersion 返回指定历史版本，确保旧研究仍能引用当时的规则定义。
func (service *StrategyDefinitionsService) GetVersion(
	ctx context.Context, ref string, version uint64,
) (strategy.Version, error) {
	if service == nil || service.repository == nil || ctx == nil || version == 0 {
		return strategy.Version{}, ErrStrategyDefinitionsUnavailable
	}
	if err := strategy.ValidateReference(ref); err != nil {
		return strategy.Version{}, err
	}
	return service.repository.GetVersion(ctx, ref, version)
}

// List 按稳定游标查询策略定义，限制单页数量，避免一次读取全部历史配置。
func (service *StrategyDefinitionsService) List(
	ctx context.Context, before *strategy.Cursor, limit int,
) ([]strategy.Strategy, error) {
	if service == nil || service.repository == nil || ctx == nil || limit < 1 || limit > 50 {
		return nil, ErrStrategyDefinitionsUnavailable
	}
	if before != nil && (before.CreatedAt.IsZero() || strategy.ValidateReference(before.StrategyRef) != nil) {
		return nil, strategy.ErrInvalidReference
	}
	return service.repository.List(ctx, before, limit)
}

func newStrategyReference() (string, error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	return "strategy_" + hex.EncodeToString(random[:]), nil
}
