package app

import "errors"

// Data 授权错误的公开分类哨兵。跨模块消费者只需依赖本包即可判断授权失败语义，
// 不接触 Data 内部 application 包。application 包的同名错误是这些哨兵的别名，
// errors.Is 对两者等价。
var (
	ErrAuthorizationUnavailable = errors.New("data authorization application unavailable")
	ErrAuthorizationDenied      = errors.New("data authorization denied")
	ErrAuthorizationInvalid     = errors.New("data authorization reference invalid")
)

type AuthorizationKind string

const (
	AuthorizationNone        AuthorizationKind = ""
	AuthorizationDenied      AuthorizationKind = "denied"
	AuthorizationUnavailable AuthorizationKind = "unavailable"
	AuthorizationInvalid     AuthorizationKind = "invalid"
)

// ClassifyAuthorizationError 把授权错误投影为公开分类。
func ClassifyAuthorizationError(err error) AuthorizationKind {
	switch {
	case errors.Is(err, ErrAuthorizationDenied):
		return AuthorizationDenied
	case errors.Is(err, ErrAuthorizationUnavailable):
		return AuthorizationUnavailable
	case errors.Is(err, ErrAuthorizationInvalid):
		return AuthorizationInvalid
	default:
		return AuthorizationNone
	}
}
