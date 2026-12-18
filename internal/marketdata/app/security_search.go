package app

import (
	"context"
	"time"
)

// SecuritySearchQuery 是证券目录搜索请求；搜索范围、Provider 优先级和缓存由 Data 管理。
type SecuritySearchQuery struct {
	Query string
	Limit int
}

// SecuritySearchItem 只描述证券身份，不包含行情或财务事实。
type SecuritySearchItem struct {
	Symbol   string
	Code     string
	Name     string
	Exchange string
}

// SecuritySearchSnapshot 保留证券目录来源、版本、获取时间和质量状态。
type SecuritySearchSnapshot struct {
	Query          string
	Total          int
	Items          []SecuritySearchItem
	Source         string
	SourceVersion  string
	FetchedAt      time.Time
	QualityStatus  QualityStatus
	QualityReasons []string
}

// SecuritySearchReader 是供需要证券名称/代码解析的消费者使用的窄 Application Port。
type SecuritySearchReader interface {
	SearchStocks(ctx context.Context, query SecuritySearchQuery) (SecuritySearchSnapshot, error)
}
