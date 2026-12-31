package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/gowebpki/jcs"
)

var ErrInvalidDeliveryPlan = errors.New("notification: invalid delivery plan")

type DeliveryPlan struct {
	SourceModule           string `json:"source_module"`
	EventID                string `json:"event_id"`
	SubscriptionID         string `json:"subscription_id"`
	ChannelRef             string `json:"channel_ref"`
	TemplateID             string `json:"template_id"`
	PayloadFingerprint     string `json:"payload_fingerprint"`
	PlanFingerprint        string `json:"plan_fingerprint"`
	DeliveryID             string `json:"delivery_id"`
	DeliveryIdempotencyKey string `json:"delivery_idempotency_key"`
}

type deliveryPlanFingerprintInput struct {
	SourceModule       string `json:"source_module"`
	EventID            string `json:"event_id"`
	SubscriptionID     string `json:"subscription_id"`
	ChannelRef         string `json:"channel_ref"`
	TemplateID         string `json:"template_id"`
	PayloadFingerprint string `json:"payload_fingerprint"`
}

func (p DeliveryPlan) Validate() error {
	switch p.SourceModule {
	case "quant", "research", "researchflow":
	default:
		return fmt.Errorf("%w: unsupported source module", ErrInvalidDeliveryPlan)
	}
	if p.EventID == "" || p.SubscriptionID == "" ||
		p.ChannelRef == "" ||
		p.TemplateID == "" ||
		p.DeliveryID == "" || p.DeliveryIdempotencyKey == "" {
		return ErrInvalidDeliveryPlan
	}
	if len(p.PayloadFingerprint) != sha256.Size*2 || strings.ToLower(p.PayloadFingerprint) != p.PayloadFingerprint {
		return fmt.Errorf("%w: invalid payload fingerprint", ErrInvalidDeliveryPlan)
	}
	if _, err := hex.DecodeString(p.PayloadFingerprint); err != nil {
		return fmt.Errorf("%w: invalid payload fingerprint", ErrInvalidDeliveryPlan)
	}
	return nil
}

func (p DeliveryPlan) CalculateFingerprint() (string, error) {
	if err := p.Validate(); err != nil {
		return "", err
	}
	input := deliveryPlanFingerprintInput{
		SourceModule: p.SourceModule, EventID: p.EventID,
		SubscriptionID:     p.SubscriptionID,
		ChannelRef:         p.ChannelRef,
		TemplateID:         p.TemplateID,
		PayloadFingerprint: p.PayloadFingerprint,
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		return "", fmt.Errorf("notification: encode delivery plan fingerprint: %w", err)
	}
	canonical, err := jcs.Transform(encoded)
	if err != nil {
		return "", fmt.Errorf("notification: canonicalize delivery plan fingerprint: %w", err)
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

func (p DeliveryPlan) VerifyFingerprint() error {
	calculated, err := p.CalculateFingerprint()
	if err != nil {
		return err
	}
	if p.PlanFingerprint != calculated {
		return fmt.Errorf("%w: plan fingerprint mismatch", ErrInvalidDeliveryPlan)
	}
	return nil
}

// SameUniqueKey compares the immutable Delivery uniqueness tuple from the contract.
func (p DeliveryPlan) SameUniqueKey(other DeliveryPlan) bool {
	return p.SourceModule == other.SourceModule &&
		p.EventID == other.EventID &&
		p.SubscriptionID == other.SubscriptionID &&
		p.ChannelRef == other.ChannelRef &&
		p.TemplateID == other.TemplateID
}

var ErrDeliveryPlanConflict = errors.New("notification: delivery plan conflict")

// ValidateDeliveryPlanReplay accepts a duplicate only when the immutable unique tuple
// and its full plan fingerprint are identical.
func ValidateDeliveryPlanReplay(existing, incoming DeliveryPlan) error {
	if !existing.SameUniqueKey(incoming) ||
		existing.PlanFingerprint != incoming.PlanFingerprint ||
		existing.DeliveryID != incoming.DeliveryID ||
		existing.DeliveryIdempotencyKey != incoming.DeliveryIdempotencyKey {
		return ErrDeliveryPlanConflict
	}
	return nil
}
