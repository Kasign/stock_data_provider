package application

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"sync"

	"example.com/stock-analysis-flow/internal/notification/domain"
)

var (
	ErrChannelAdapterUnavailable = errors.New("notification: channel adapter unavailable")
	ErrChannelNotFound           = errors.New("notification: channel config not found")
	ErrChannelSnapshotMismatch   = errors.New("notification: channel adapter snapshot mismatch")
)

type channelRegistration struct {
	snapshot domain.ChannelConfigSnapshot
	adapter  ChannelAdapter
}

// ChannelRegistry 保存当前渠道 Adapter 注册。它是进程内运行时登记，不是持久化 Repository。
type ChannelRegistry struct {
	mu            sync.RWMutex
	registrations map[string]channelRegistration
}

func NewChannelRegistry() *ChannelRegistry {
	return &ChannelRegistry{registrations: make(map[string]channelRegistration)}
}

func (r *ChannelRegistry) Register(adapter ChannelAdapter) error {
	if r == nil || adapter == nil {
		return ErrChannelAdapterUnavailable
	}
	return r.RegisterSnapshot(adapter.ConfigSnapshot(), adapter)
}

// RegisterSnapshot 将当前配置快照与运行时 Adapter 绑定。
// 同一 channel_ref 再次注册时直接覆盖，保证发送始终使用最新配置。
func (r *ChannelRegistry) RegisterSnapshot(expected domain.ChannelConfigSnapshot, adapter ChannelAdapter) error {
	if r == nil || adapter == nil {
		return ErrChannelAdapterUnavailable
	}
	snapshot := cloneChannelSnapshot(expected)
	if err := snapshot.Validate(); err != nil {
		return err
	}
	actual := cloneChannelSnapshot(adapter.ConfigSnapshot())
	if err := actual.Validate(); err != nil {
		return err
	}
	if !equalChannelSnapshot(snapshot, actual) {
		return ErrChannelSnapshotMismatch
	}
	sort.Strings(snapshot.RetryableErrorCodes)

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.registrations == nil {
		r.registrations = make(map[string]channelRegistration)
	}
	r.registrations[snapshot.ChannelRef] = channelRegistration{snapshot: snapshot, adapter: adapter}
	return nil
}

func (r *ChannelRegistry) Resolve(ctx context.Context, channelRef string) (ChannelAdapter, error) {
	if r == nil || ctx == nil {
		return nil, ErrChannelAdapterUnavailable
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.RLock()
	registration, exists := r.registrations[channelRef]
	r.mu.RUnlock()
	if !exists {
		return nil, ErrChannelNotFound
	}
	return &boundChannelAdapter{
		snapshot: cloneChannelSnapshot(registration.snapshot),
		adapter:  registration.adapter,
	}, nil
}

type boundChannelAdapter struct {
	snapshot domain.ChannelConfigSnapshot
	adapter  ChannelAdapter
}

func (a *boundChannelAdapter) ConfigSnapshot() domain.ChannelConfigSnapshot {
	return cloneChannelSnapshot(a.snapshot)
}

func (a *boundChannelAdapter) Send(ctx context.Context, request domain.ChannelSendRequest) (domain.ChannelSendResult, error) {
	if a == nil || a.adapter == nil || ctx == nil {
		return domain.ChannelSendResult{}, ErrChannelAdapterUnavailable
	}
	if err := ctx.Err(); err != nil {
		return domain.ChannelSendResult{
			Outcome: domain.ChannelOutcomeNotSent, ErrorCode: "context_cancelled",
		}, err
	}
	if err := request.Validate(a.snapshot); err != nil {
		return domain.ChannelSendResult{
			Outcome: domain.ChannelOutcomeNotSent, ErrorCode: "request_rejected",
		}, err
	}

	result, sendErr := a.adapter.Send(ctx, request)
	if err := result.Validate(a.snapshot.Capabilities); err != nil {
		ambiguous := domain.ChannelSendResult{
			Outcome: domain.ChannelOutcomeAmbiguous, ErrorCode: "adapter_invalid_result",
		}
		return ambiguous, fmt.Errorf("notification: adapter returned invalid send result: %w", err)
	}
	if sendErr != nil && result.Outcome == domain.ChannelOutcomeAccepted {
		ambiguous := domain.ChannelSendResult{
			Outcome: domain.ChannelOutcomeAmbiguous, ErrorCode: "adapter_error_after_send",
		}
		return ambiguous, sendErr
	}
	return result, sendErr
}

func cloneChannelSnapshot(snapshot domain.ChannelConfigSnapshot) domain.ChannelConfigSnapshot {
	cloned := snapshot
	cloned.RetryableErrorCodes = append([]string(nil), snapshot.RetryableErrorCodes...)
	return cloned
}

// EqualChannelSnapshot is used by tests and diagnostics to compare
// registration metadata without exposing adapter implementation details.
func equalChannelSnapshot(left, right domain.ChannelConfigSnapshot) bool {
	left = cloneChannelSnapshot(left)
	right = cloneChannelSnapshot(right)
	sort.Strings(left.RetryableErrorCodes)
	sort.Strings(right.RetryableErrorCodes)
	return reflect.DeepEqual(left, right)
}
