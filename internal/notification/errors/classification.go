// Package errors 定义 Notification 事件错误的公开分类，供跨模块消费者判断，
// 避免消费者 import Notification 内部 schema/domain 包的错误哨兵。
package errors

import (
	"errors"

	notificationapplication "example.com/stock-analysis-flow/internal/notification/application"
	notificationdomain "example.com/stock-analysis-flow/internal/notification/domain"
	notificationschema "example.com/stock-analysis-flow/internal/notification/schema"
)

// 跨模块消费的 DTO/类型别名（定义仍由内部包维护）。
type (
	ResourceLimits = notificationschema.ResourceLimits
	EventReceiver  = notificationapplication.EventReceiver
)

// ErrInboxIdempotencyConflict is the stable cross-module sentinel for an immutable Inbox identity conflict.
var ErrInboxIdempotencyConflict = notificationdomain.ErrInboxIdempotencyConflict

// IsPermanentEventError 判断事件接收错误是否为永久性错误（不可重试）。
// 分类逻辑与 Server relay 原有判断逐条一致，哨兵定义仍由 schema/domain 维护。
func IsPermanentEventError(err error) bool {
	return errors.Is(err, notificationschema.ErrUnknownSchema) ||
		errors.Is(err, notificationschema.ErrSourceModuleMismatch) ||
		errors.Is(err, notificationschema.ErrSchemaValidation) ||
		errors.Is(err, notificationschema.ErrInvalidEventJSON) ||
		errors.Is(err, notificationschema.ErrEventResourceLimitExceeded) ||
		errors.Is(err, notificationdomain.ErrInvalidPayloadFingerprint) ||
		errors.Is(err, notificationdomain.ErrPayloadFingerprintMismatch) ||
		errors.Is(err, notificationdomain.ErrInboxIdempotencyConflict)
}
