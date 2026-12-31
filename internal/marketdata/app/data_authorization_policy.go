package app

import (
	"context"
	"encoding/json"
	"errors"

	"example.com/stock-analysis-flow/internal/marketdata/authorization"
)

var (
	ErrDataAuthorizationPolicyNotPublished = errors.New("market-data authorization policy not published")
)

// DataAuthorizationPolicyRepository 仅供 Data Owner Application 使用。
// 每个数据类只保存当前策略，保存时直接覆盖。
type DataAuthorizationPolicyRepository interface {
	SaveDataAuthorizationPolicy(context.Context, authorization.PolicyRecord) error
	ResolveCurrentDataAuthorizationPolicy(context.Context) (authorization.CurrentPolicy, error)
}

// DataAuthorizationPolicyRefResolver 按数据类解析当前策略。
//
// 它与 DataAuthorizationPolicyRepository 分开定义：既有实现只需实现日线数据类，
// 未实现本接口的仓储在签发其他数据类授权时必须失败（fail-closed），而不是回落到日线策略。
type DataAuthorizationPolicyRefResolver interface {
	ResolveCurrentDataAuthorizationPolicyByRef(context.Context, string) (authorization.CurrentPolicy, error)
}

// DataAuthorizationDecision 是 Data Owner 授权决策的不可变持久化对象。
type DataAuthorizationDecision struct {
	AuthorizationRef json.RawMessage
	PolicySnapshot   json.RawMessage
}

// DataAuthorizationDecisionStore 持久化授权决策，并在读取时检查撤销状态。
type DataAuthorizationDecisionStore interface {
	AppendDataAuthorizationDecision(context.Context, DataAuthorizationDecision) error
	GetDataAuthorizationDecision(context.Context, string) (DataAuthorizationDecision, error)
}
