package app

import "errors"

// PIT 读取阶段"查不到可用版本"的哨兵。
//
// 这两个错误表达的是**输入缺口**（该 symbol/时点没有落库过可用 revision），
// 不是基础设施故障：存储查询本身成功返回，只是没有符合条件的记录。
// 把它下沉到 app 包，是为了让 Service 与 Application 两侧都能用同一个哨兵做
// 分类，而不必让 Application 反向依赖 Service 实现包。
//
// 基础设施故障（查询失败、连接中断）继续使用各自包内的独立错误，不得复用
// 这两个哨兵，否则会把"缺数据"误报成"存储坏了"。
var (
	ErrDailyBarsPITNotFound = errors.New(
		"no coherent daily-bar revisions are available for the requested research cutoff")
	ErrTradingStatusPITNotFound = errors.New(
		"no usable security-trading-status revision is available for the requested research cutoff")
)
