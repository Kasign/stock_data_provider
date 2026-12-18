package app

import "errors"

// PIT 读取阶段“查不到符合研究业务截止时间的历史版本”哨兵。
//
// 这两个错误表达的是输入缺口：存储查询成功，但没有来源业务时间符合研究截止点的历史事实。
// 事后采集的历史事实仍可使用；FetchedAt、RecordedAt、NormalizedAt、SystemObservedAt
// 只作审计，不决定历史事实是否可用。缺少可靠来源业务时间或历史版本证据时必须 fail-closed，
// 不得用采集、入库或系统观察时间替代来源业务时间，也不得回退到实时 Provider。
// 基础设施故障（查询失败、连接中断）继续使用各自包内的独立错误，不得复用这两个哨兵，
// 否则会把“缺数据”误报成“存储坏了”。
var (
	ErrDailyBarsPITNotFound = errors.New(
		"no coherent daily-bar revisions are available for the requested research cutoff")
	ErrTradingStatusPITNotFound = errors.New(
		"no usable security-trading-status revision is available for the requested research cutoff")
)
