package application

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"example.com/stock-analysis-flow/internal/notification/domain"
	"github.com/gowebpki/jcs"
)

var (
	ErrFanoutFilterMatcherUnavailable    = errors.New("notification: fanout filter matcher is unavailable")
	ErrFanoutChannelSelectorUnavailable  = errors.New("notification: fanout channel selector is unavailable")
	ErrFanoutTemplateSelectorUnavailable = errors.New("notification: fanout template selector is unavailable")
)

// SubscriptionFilterMatcher validates the filter document for the event type and evaluates
// only its declared semantics. It must not interpret arbitrary JSON as a query language.
type SubscriptionFilterMatcher interface {
	Matches(ctx context.Context, event domain.EventEnvelope, subscription domain.Subscription) (bool, error)
}

// FanoutChannelConfigSelector 读取当前渠道配置，供本次 DeliveryPlan 使用。
// 停用渠道必须原样返回，不得静默替换。
type FanoutChannelConfigSelector interface {
	ResolveForFanout(ctx context.Context, subscription domain.Subscription) (domain.ChannelConfigSnapshot, error)
}

// FanoutTemplateSelector 确认当前模板存在且事件类型匹配。
type FanoutTemplateSelector interface {
	ResolveForFanout(ctx context.Context, templateID, eventType string) error
}

// ProductionFanoutPlanFactory builds a deterministic immutable DeliveryPlan from
// the resolved Notification channel and template configuration.
type ProductionFanoutPlanFactory struct {
	filters   SubscriptionFilterMatcher
	channels  FanoutChannelConfigSelector
	templates FanoutTemplateSelector
}

func NewProductionFanoutPlanFactory(
	filters SubscriptionFilterMatcher,
	channels FanoutChannelConfigSelector,
	templates FanoutTemplateSelector,
) (*ProductionFanoutPlanFactory, error) {
	if channels == nil {
		return nil, ErrFanoutChannelSelectorUnavailable
	}
	if templates == nil {
		return nil, ErrFanoutTemplateSelectorUnavailable
	}
	return &ProductionFanoutPlanFactory{
		filters: filters, channels: channels, templates: templates,
	}, nil
}

func (f *ProductionFanoutPlanFactory) Build(
	ctx context.Context,
	event domain.EventEnvelope,
	subscription domain.Subscription,
) (FanoutPlanDecision, error) {
	if f == nil || f.channels == nil || f.templates == nil || ctx == nil {
		return FanoutPlanDecision{}, ErrFanoutConfigurationInvalid
	}
	if err := validateFanoutSubscription(event, subscription); err != nil {
		return FanoutPlanDecision{}, err
	}
	if err := ctx.Err(); err != nil {
		return FanoutPlanDecision{}, err
	}
	if err := event.VerifyPayloadFingerprint(); err != nil {
		return FanoutPlanDecision{}, err
	}

	if hasSubscriptionFilters(subscription.Filters) {
		if f.filters == nil {
			return FanoutPlanDecision{}, ErrFanoutFilterMatcherUnavailable
		}
		matched, err := f.filters.Matches(ctx, event, subscription)
		if err != nil {
			return FanoutPlanDecision{}, err
		}
		if !matched {
			return FanoutPlanDecision{Matched: false}, nil
		}
	}

	channel, err := f.channels.ResolveForFanout(ctx, subscription)
	if err != nil {
		return FanoutPlanDecision{}, err
	}
	if err := channel.Validate(); err != nil {
		return FanoutPlanDecision{}, err
	}
	if channel.ChannelRef != subscription.ChannelRef || !channel.Enabled {
		return FanoutPlanDecision{}, domain.ErrInvalidChannelConfig
	}

	if err := f.templates.ResolveForFanout(
		ctx, subscription.TemplateID, event.EventType,
	); err != nil {
		return FanoutPlanDecision{}, err
	}

	plan := domain.DeliveryPlan{
		SourceModule: event.SourceModule, EventID: event.EventID,
		SubscriptionID:     subscription.SubscriptionID,
		ChannelRef:         channel.ChannelRef,
		TemplateID:         subscription.TemplateID,
		PayloadFingerprint: event.PayloadFingerprint,
	}
	if err := assignDeterministicDeliveryIdentity(&plan); err != nil {
		return FanoutPlanDecision{}, err
	}
	fingerprint, err := plan.CalculateFingerprint()
	if err != nil {
		return FanoutPlanDecision{}, err
	}
	plan.PlanFingerprint = fingerprint
	if err := plan.Validate(); err != nil {
		return FanoutPlanDecision{}, err
	}
	if err := plan.VerifyFingerprint(); err != nil {
		return FanoutPlanDecision{}, err
	}
	if err := ctx.Err(); err != nil {
		return FanoutPlanDecision{}, err
	}
	return FanoutPlanDecision{Matched: true, Plan: plan}, nil
}

// validateFanoutSubscription enforces the frozen Subscription field contract
// before resolving any downstream dependency. Event-specific filter schema lookup
// and matching are still performed by SubscriptionFilterMatcher.
func validateFanoutSubscription(event domain.EventEnvelope, subscription domain.Subscription) error {
	if subscription.Status != domain.SubscriptionActive ||
		subscription.SubscriptionID == "" ||
		subscription.OwnerRef == "" || subscription.EventType == "" ||
		subscription.EventType != event.EventType || subscription.ChannelRef == "" ||
		subscription.TemplateID == "" ||
		subscription.CreatedAt.IsZero() || subscription.UpdatedAt.IsZero() || subscription.EffectiveAt.IsZero() ||
		subscription.CreatedAt.Location() != time.UTC || subscription.UpdatedAt.Location() != time.UTC ||
		subscription.EffectiveAt.Location() != time.UTC ||
		subscription.UpdatedAt.Before(subscription.CreatedAt) || subscription.EffectiveAt.Before(subscription.CreatedAt) {
		return domain.ErrInvalidSubscription
	}
	filters := bytes.TrimSpace(subscription.Filters)
	if len(filters) == 0 || bytes.Equal(filters, []byte("null")) {
		return nil
	}
	if err := domain.ValidateSubscriptionFilterDocument(subscription.Filters); err != nil {
		return fmt.Errorf("%w: invalid filter document: %v", domain.ErrInvalidSubscription, err)
	}
	return nil
}

func hasSubscriptionFilters(filters json.RawMessage) bool {
	trimmed := bytes.TrimSpace(filters)
	return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
}

type deliveryPlanIdentityInput struct {
	SourceModule   string `json:"source_module"`
	EventID        string `json:"event_id"`
	SubscriptionID string `json:"subscription_id"`
	ChannelRef     string `json:"channel_ref"`
	TemplateID     string `json:"template_id"`
}

func assignDeterministicDeliveryIdentity(plan *domain.DeliveryPlan) error {
	if plan == nil {
		return domain.ErrInvalidDeliveryPlan
	}
	input := deliveryPlanIdentityInput{
		SourceModule: plan.SourceModule, EventID: plan.EventID,
		SubscriptionID: plan.SubscriptionID,
		ChannelRef:     plan.ChannelRef,
		TemplateID:     plan.TemplateID,
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		return fmt.Errorf("notification: encode delivery identity: %w", err)
	}
	canonical, err := jcs.Transform(encoded)
	if err != nil {
		return fmt.Errorf("notification: canonicalize delivery identity: %w", err)
	}
	sum := sha256.Sum256(canonical)
	digest := hex.EncodeToString(sum[:])
	plan.DeliveryID = "ntf_" + digest[:32]
	plan.DeliveryIdempotencyKey = "notification-delivery-" + digest
	return nil
}

// ValidateFanoutPlanInput 检查 Fan-out 使用的当前渠道和模板身份。
func ValidateFanoutPlanInput(event domain.EventEnvelope, subscription domain.Subscription, channel domain.ChannelConfigSnapshot) error {
	if subscription.EventType != event.EventType || subscription.ChannelRef != channel.ChannelRef ||
		subscription.TemplateID == "" {
		return domain.ErrInvalidDeliveryPlan
	}
	if err := channel.Validate(); err != nil {
		return err
	}
	if !channel.Enabled {
		return domain.ErrChannelDisabled
	}
	return nil
}
