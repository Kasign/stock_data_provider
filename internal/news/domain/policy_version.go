package domain

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

const (
	NewsPolicyTypeSource         = "source"
	NewsPolicyTypeEndpoint       = "endpoint"
	NewsPolicyTypeProviderOutput = "provider_output"
)

var ErrNewsPolicyInvalid = errors.New("news.policy.invalid")

// NewsPolicyRecord 是当前授权策略的持久化记录。每个策略引用只保存一份当前定义。
type NewsPolicyRecord struct {
	PolicyType  string
	PolicyRef   string
	Payload     []byte
	PayloadHash string
	UpdatedAt   time.Time
}

// ValidateNewsPolicyRecord 校验策略身份、当前载荷及其时间/状态字段。
// PayloadHash 由调用方按原始 Payload 字节计算；持久层会再次核验。
func ValidateNewsPolicyRecord(value NewsPolicyRecord) error {
	if !canonicalOpaqueRef(value.PolicyType) ||
		!canonicalOpaqueRef(value.PolicyRef) ||
		value.UpdatedAt.IsZero() || value.UpdatedAt.Location() != time.UTC ||
		len(value.Payload) == 0 || len(value.Payload) > 256*1024 ||
		len(value.PayloadHash) != 64 {
		return ErrNewsPolicyInvalid
	}
	switch value.PolicyType {
	case NewsPolicyTypeSource:
		var policy SourcePolicy
		if err := decodeNewsPolicyPayload(value.Payload, &policy); err != nil ||
			!validAuthorizationStatus(policy.Status, false) ||
			strings.TrimSpace(policy.EvidenceRef) == "" ||
			policy.MaxRetention < 0 || !validateMetadataFieldPaths(policy.AllowedMetadataFields) ||
			!validNewsPolicyTimeRange(policy.EffectiveAt, policy.ExpiresAt) {
			return ErrNewsPolicyInvalid
		}
	case NewsPolicyTypeEndpoint:
		var policy EndpointPolicy
		if err := decodeNewsPolicyPayload(value.Payload, &policy); err != nil ||
			!validAuthorizationStatus(policy.Status, true) ||
			(policy.HasOverrides() && strings.TrimSpace(policy.EvidenceRef) == "") ||
			(policy.MaxRetention != nil && *policy.MaxRetention < 0) ||
			!validateMetadataFieldPaths(policy.AllowedMetadataFields) ||
			!validNewsPolicyTimeRange(policy.EffectiveAt, policy.ExpiresAt) {
			return ErrNewsPolicyInvalid
		}
	case NewsPolicyTypeProviderOutput:
		var policy ProviderOutputPolicy
		if err := decodeNewsPolicyPayload(value.Payload, &policy); err != nil ||
			!validAuthorizationStatus(policy.Status, false) ||
			strings.TrimSpace(policy.EvidenceRef) == "" ||
			policy.MaxRequestRetention < 0 || policy.MaxCacheRetention < 0 ||
			policy.MaxPersistenceRetention < 0 || !validateMetadataFieldPaths(policy.AllowedMetadataFields) ||
			!validNewsPolicyTimeRange(policy.EffectiveAt, policy.ExpiresAt) {
			return ErrNewsPolicyInvalid
		}
	default:
		return ErrNewsPolicyInvalid
	}
	return nil
}

func decodeNewsPolicyPayload(payload []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("news policy payload: trailing JSON")
	}
	return nil
}

func validAuthorizationStatus(status AuthorizationStatus, allowEmpty bool) bool {
	if allowEmpty && status == "" {
		return true
	}
	switch status {
	case AuthorizationApproved, AuthorizationRestricted, AuthorizationPending, AuthorizationRevoked:
		return true
	default:
		return false
	}
}

func validNewsPolicyTimeRange(effectiveAt time.Time, expiresAt *time.Time) bool {
	return expiresAt == nil || (effectiveAt.IsZero() || expiresAt.After(effectiveAt))
}

// HashNewsPolicyPayload 计算策略载荷的内容身份。
func HashNewsPolicyPayload(payload []byte) string {
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

// ValidNewsPolicyHash 判断字符串是否为 64 位小写十六进制载荷哈希。
func ValidNewsPolicyHash(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, item := range value {
		if (item < '0' || item > '9') && (item < 'a' || item > 'f') {
			return false
		}
	}
	return true
}
