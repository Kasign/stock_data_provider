package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// CompositeCreateRunInputPreparer 顺序执行多个模块的输入准备器。
// 每个准备器只修改自己负责的字段，后一个准备器接收前一个准备器的结果。
type CompositeCreateRunInputPreparer struct {
	preparers []CreateRunInputPreparer
}

// NewCompositeCreateRunInputPreparer 组合 News、Quant 等模块的 Run 输入准备流程。
func NewCompositeCreateRunInputPreparer(preparers ...CreateRunInputPreparer) CreateRunInputPreparer {
	active := make([]CreateRunInputPreparer, 0, len(preparers))
	for _, preparer := range preparers {
		if preparer != nil {
			active = append(active, preparer)
		}
	}
	if len(active) == 0 {
		return nil
	}
	if len(active) == 1 {
		return active[0]
	}
	return &CompositeCreateRunInputPreparer{preparers: active}
}

// PrepareCreateRunParameters 把上一个准备器的结果传给下一个，保留各模块的输入修改。
func (p *CompositeCreateRunInputPreparer) PrepareCreateRunParameters(
	ctx context.Context, systemAsOf time.Time, idempotencyKey, templateRef, templateVersion string, parameters json.RawMessage,
) (json.RawMessage, error) {
	if p == nil {
		return append(json.RawMessage(nil), parameters...), nil
	}
	if ctx == nil {
		return nil, errors.New("CreateRun input preparation context is required")
	}
	prepared := append(json.RawMessage(nil), parameters...)
	for _, preparer := range p.preparers {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var err error
		prepared, err = preparer.PrepareCreateRunParameters(
			ctx, systemAsOf, idempotencyKey, templateRef, templateVersion, prepared,
		)
		if err != nil {
			return nil, err
		}
	}
	return prepared, nil
}

var _ CreateRunInputPreparer = (*CompositeCreateRunInputPreparer)(nil)
