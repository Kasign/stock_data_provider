// Package apperrors 定义 Quant 对外的公开错误分类与策略状态 DTO，
// 供 HTTP 投影等跨模块消费者使用，避免 import quant/application 内部实现包。
package apperrors

import (
	"errors"

	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
)

// PolicyErrorKind 是 Quant 策略错误的公开分类。
type PolicyErrorKind string

const (
	PolicyErrorNone         PolicyErrorKind = ""
	PolicyErrorInvalid      PolicyErrorKind = "invalid_change"
	PolicyErrorConflict     PolicyErrorKind = "version_conflict"
	PolicyErrorOwnerUnavail PolicyErrorKind = "owner_unavailable"
)

// ClassifyPolicyError 把 Quant 策略错误投影为公开分类。
// 哨兵定义仍由 quant/application 维护，本包只做分类，不复制错误值。
func ClassifyPolicyError(err error) PolicyErrorKind {
	switch {
	case errors.Is(err, quantapplication.ErrInvalidPolicyChange):
		return PolicyErrorInvalid
	case errors.Is(err, quantapplication.ErrPolicyVersionConflict):
		return PolicyErrorConflict
	case errors.Is(err, quantapplication.ErrPolicyOwnerUnavailable):
		return PolicyErrorOwnerUnavail
	default:
		return PolicyErrorNone
	}
}

// ResultAccessPolicyState 是策略状态的公开 DTO 别名（定义由 quant/application 维护）。
type ResultAccessPolicyState = quantapplication.ResultAccessPolicyState
