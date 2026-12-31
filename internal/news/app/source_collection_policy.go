package app

import (
	"context"
	"errors"

	"example.com/stock-analysis-flow/internal/news/domain"
)

var ErrSourceCollectionPolicyUnavailable = errors.New("news: current source collection policy unavailable")

// CurrentSourceCollectionPolicyResolver 读取当前 Source/Endpoint 策略。
// Endpoint 策略不存在时返回 nil Endpoint。
type CurrentSourceCollectionPolicyResolver interface {
	ResolveCurrentSourceCollectionPolicies(
		context.Context,
		string,
		string,
	) (domain.SourcePolicy, string, *domain.EndpointPolicy, string, error)
}
