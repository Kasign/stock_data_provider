package strategy

import (
	"context"
	"time"
)

// Repository 持久化当前策略定义；每个策略只保存一份可编辑定义。
type Repository interface {
	Create(ctx context.Context, ref string, definition Definition, createdAt time.Time) (Strategy, error)
	Update(ctx context.Context, ref string, definition Definition, updatedAt time.Time) (Strategy, error)
	Get(ctx context.Context, ref string) (Strategy, error)
	List(ctx context.Context, before *Cursor, limit int) ([]Strategy, error)
}
