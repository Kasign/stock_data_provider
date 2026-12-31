package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/authorization"
	"example.com/stock-analysis-flow/internal/platform/security"
)

var (
	ErrDataPolicyOwnerUnavailable = errors.New("data authorization policy owner unavailable")
	ErrDataPolicyNotPublished     = errors.New("data authorization policy not published")
	ErrDataPolicyOwnerDenied      = errors.New("data authorization policy owner denied")
	ErrDataPolicyInvalidChange    = errors.New("data authorization policy change invalid")
)

// DataAuthorizationPolicyOwner 是 Data 策略的唯一保存边界。
// 策略内容由 Owner Session 明确提交；每个数据类只保留当前定义。
type DataAuthorizationPolicyOwner struct {
	repository app.DataAuthorizationPolicyRepository
	now        func() time.Time
}

func NewDataAuthorizationPolicyOwner(repository app.DataAuthorizationPolicyRepository) (*DataAuthorizationPolicyOwner, error) {
	if repository == nil {
		return nil, ErrDataPolicyOwnerUnavailable
	}
	return &DataAuthorizationPolicyOwner{
		repository: repository,
		now:        func() time.Time { return time.Now().UTC() },
	}, nil
}

// Current 返回日线数据类的当前策略。
func (owner *DataAuthorizationPolicyOwner) Current(ctx context.Context) (authorization.CurrentPolicy, error) {
	return owner.CurrentFor(ctx, authorization.DailyBarsPolicyRef)
}

// CurrentFor 返回指定数据类的当前策略。未保存或存储不可用时均返回错误，不合成默认策略。
func (owner *DataAuthorizationPolicyOwner) CurrentFor(ctx context.Context, policyRef string) (authorization.CurrentPolicy, error) {
	if owner == nil || owner.repository == nil || ctx == nil || !authorization.ValidDataPolicyRef(policyRef) {
		return authorization.CurrentPolicy{}, ErrDataPolicyOwnerUnavailable
	}
	if _, err := requireDataPolicyOwnerSession(ctx); err != nil {
		return authorization.CurrentPolicy{}, err
	}
	current, err := owner.resolveCurrent(ctx, policyRef)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return authorization.CurrentPolicy{}, ctxErr
		}
		if errors.Is(err, app.ErrDataAuthorizationPolicyNotPublished) {
			return authorization.CurrentPolicy{}, ErrDataPolicyNotPublished
		}
		return authorization.CurrentPolicy{}, ErrDataPolicyOwnerUnavailable
	}
	if _, err := authorization.DecodePolicyRecordFor(current.Record, policyRef); err != nil {
		return authorization.CurrentPolicy{}, ErrDataPolicyOwnerUnavailable
	}
	if err := authorization.ValidatePolicy(current.Policy); err != nil {
		return authorization.CurrentPolicy{}, ErrDataPolicyOwnerUnavailable
	}
	return cloneCurrentDataPolicy(current), nil
}

// Save 覆盖保存日线数据类的当前策略。
func (owner *DataAuthorizationPolicyOwner) Save(
	ctx context.Context,
	policy authorization.DataAccessPolicy,
) (authorization.CurrentPolicy, error) {
	return owner.SaveFor(ctx, authorization.DailyBarsPolicyRef, policy)
}

// SaveFor 覆盖保存指定数据类的当前策略。
func (owner *DataAuthorizationPolicyOwner) SaveFor(
	ctx context.Context,
	policyRef string,
	policy authorization.DataAccessPolicy,
) (authorization.CurrentPolicy, error) {
	if owner == nil || owner.repository == nil || ctx == nil || !authorization.ValidDataPolicyRef(policyRef) {
		return authorization.CurrentPolicy{}, ErrDataPolicyInvalidChange
	}
	if _, err := requireDataPolicyOwnerSession(ctx); err != nil {
		return authorization.CurrentPolicy{}, err
	}
	if err := ctx.Err(); err != nil {
		return authorization.CurrentPolicy{}, err
	}
	if err := authorization.ValidatePolicy(policy); err != nil {
		return authorization.CurrentPolicy{}, ErrDataPolicyInvalidChange
	}
	payload, err := json.Marshal(policy)
	if err != nil {
		return authorization.CurrentPolicy{}, ErrDataPolicyInvalidChange
	}
	updatedAt := owner.now()
	if updatedAt.IsZero() || updatedAt.Location() != time.UTC {
		return authorization.CurrentPolicy{}, ErrDataPolicyOwnerUnavailable
	}
	sum := sha256.Sum256(payload)
	record := authorization.PolicyRecord{
		PolicyType:  authorization.DataAccessPolicyType,
		PolicyRef:   policyRef,
		Payload:     payload,
		PayloadHash: hex.EncodeToString(sum[:]),
		UpdatedAt:   updatedAt,
	}
	savedPolicy, err := authorization.DecodePolicyRecordFor(record, policyRef)
	if err != nil {
		return authorization.CurrentPolicy{}, ErrDataPolicyInvalidChange
	}
	if err := owner.repository.SaveDataAuthorizationPolicy(ctx, record); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return authorization.CurrentPolicy{}, ctxErr
		}
		return authorization.CurrentPolicy{}, ErrDataPolicyOwnerUnavailable
	}
	return cloneCurrentDataPolicy(authorization.CurrentPolicy{
		Record: record,
		Policy: savedPolicy,
	}), nil
}

// resolveCurrent 按数据类解析当前策略：日线走既有方法，
// 其他数据类必须由仓储显式支持，否则失败而不是回落到日线策略。
func (owner *DataAuthorizationPolicyOwner) resolveCurrent(ctx context.Context, policyRef string) (authorization.CurrentPolicy, error) {
	if policyRef == authorization.DailyBarsPolicyRef {
		return owner.repository.ResolveCurrentDataAuthorizationPolicy(ctx)
	}
	resolver, ok := owner.repository.(app.DataAuthorizationPolicyRefResolver)
	if !ok {
		return authorization.CurrentPolicy{}, ErrDataPolicyOwnerUnavailable
	}
	return resolver.ResolveCurrentDataAuthorizationPolicyByRef(ctx, policyRef)
}

func requireDataPolicyOwnerSession(ctx context.Context) (security.Principal, error) {
	principal, ok := security.PrincipalFromContextValue(ctx)
	if !ok || principal.Kind != security.IdentityOwner ||
		principal.AuthMethod != security.AuthMethodOwnerSession || principal.Subject != "owner" {
		return security.Principal{}, ErrDataPolicyOwnerDenied
	}
	return principal, nil
}

func cloneCurrentDataPolicy(value authorization.CurrentPolicy) authorization.CurrentPolicy {
	value.Record.Payload = append([]byte(nil), value.Record.Payload...)
	value.Policy.AllowedSubjects = append([]string(nil), value.Policy.AllowedSubjects...)
	value.Policy.AllowedPurposes = append([]string(nil), value.Policy.AllowedPurposes...)
	value.Policy.RequiredScopes = append([]string(nil), value.Policy.RequiredScopes...)
	if value.Policy.ExpiresAt != nil {
		expiresAt := *value.Policy.ExpiresAt
		value.Policy.ExpiresAt = &expiresAt
	}
	return value
}
