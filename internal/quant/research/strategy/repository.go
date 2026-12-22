package strategy

import (
	"context"
	"time"
)

// Repository 是策略定义的持久化端口。策略版本与 Quant Result 分开存储；
// 每次编辑都追加新版本，调用方必须提供读取时看到的版本号以检测并发覆盖。
type Repository interface {
	Create(ctx context.Context, ref string, definition Definition, createdAt time.Time) (Version, error)
	AppendVersion(ctx context.Context, ref string, expectedVersion uint64, definition Definition, createdAt time.Time) (Version, error)
	Get(ctx context.Context, ref string) (Strategy, error)
	GetVersion(ctx context.Context, ref string, version uint64) (Version, error)
	List(ctx context.Context, before *Cursor, limit int) ([]Strategy, error)
}
