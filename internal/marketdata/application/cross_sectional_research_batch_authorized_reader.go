package application

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/authorization"
)

// AuthorizedCrossSectionalResearchBatchSnapshotReader 在同一仓储事务后复核主体、用途、有效期和当前策略。
type AuthorizedCrossSectionalResearchBatchSnapshotReader struct {
	repository app.DataAuthorizedCrossSectionalResearchBatchRepository
	now        func() time.Time
}

var ErrAuthorizedCrossSectionalResearchBatchSnapshotUnavailable = errors.New("authorized cross-sectional research batch snapshot reader unavailable")

func NewAuthorizedCrossSectionalResearchBatchSnapshotReader(
	repository app.DataAuthorizedCrossSectionalResearchBatchRepository,
) (*AuthorizedCrossSectionalResearchBatchSnapshotReader, error) {
	if repository == nil {
		return nil, ErrAuthorizedCrossSectionalResearchBatchSnapshotUnavailable
	}
	return &AuthorizedCrossSectionalResearchBatchSnapshotReader{
		repository: repository, now: func() time.Time { return time.Now().UTC() },
	}, nil
}

// Read 只有当独立横截面策略、授权主体和快照内容全部匹配时才返回 Payload。
func (r *AuthorizedCrossSectionalResearchBatchSnapshotReader) Read(
	ctx context.Context, snapshotRef, authorizationRef, purpose string,
) (app.CrossSectionalResearchBatchSnapshot, error) {
	if r == nil || r.repository == nil || ctx == nil {
		return app.CrossSectionalResearchBatchSnapshot{}, ErrAuthorizedCrossSectionalResearchBatchSnapshotUnavailable
	}
	_, subjectRef, scopes, err := trustedDataPrincipal(ctx)
	if err != nil {
		return app.CrossSectionalResearchBatchSnapshot{}, err
	}
	decision, snapshot, current, err := r.repository.ReadDataAuthorizedCrossSectionalResearchBatchSnapshot(ctx, authorizationRef, snapshotRef)
	if err != nil {
		return app.CrossSectionalResearchBatchSnapshot{}, err
	}
	var ref dataAuthorizationRef
	if err := json.Unmarshal(decision.AuthorizationRef, &ref); err != nil {
		return app.CrossSectionalResearchBatchSnapshot{}, ErrDataAuthorizationInvalid
	}
	var policySnapshot authorizedDataPolicySnapshot
	if err := json.Unmarshal(decision.PolicySnapshot, &policySnapshot); err != nil {
		return app.CrossSectionalResearchBatchSnapshot{}, ErrDataAuthorizationInvalid
	}
	if ref.SchemaVersion != "1.0.0" || ref.AuthorizationRef != authorizationRef ||
		ref.PolicyOwner != "data" || ref.Decision != "allowed" || ref.ContentLevel != "full" ||
		ref.SubjectRef != subjectRef || ref.ResourceRef != snapshotRef || ref.PurposeCode != purpose ||
		len(ref.Conditions) != 0 || ref.PolicyVersion != current.Version.PolicyVersion ||
		policySnapshot.SchemaVersion != "1.0.0" || policySnapshot.SnapshotRef != ref.PolicyVersion ||
		current.Version.PolicyType != authorization.DataAccessPolicyType ||
		current.Version.PolicyRef != authorization.CrossSectionalResearchPolicyRef ||
		len(policySnapshot.Policies) != 1 ||
		policySnapshot.Policies[0].PolicyType != authorization.DataAccessPolicyType ||
		policySnapshot.Policies[0].PolicyRef != authorization.CrossSectionalResearchPolicyRef ||
		policySnapshot.Policies[0].PolicyVersion != current.Version.PolicyVersion ||
		snapshot.SnapshotRef != snapshotRef || snapshot.Payload.CallerRef != subjectRef ||
		snapshot.Payload.PurposeCode != purpose {
		return app.CrossSectionalResearchBatchSnapshot{}, ErrDataAuthorizationDenied
	}
	now := r.now().UTC()
	if ref.ExpiresAt != nil {
		expiresAt, parseErr := time.Parse(time.RFC3339Nano, *ref.ExpiresAt)
		if parseErr != nil || !now.Before(expiresAt) {
			return app.CrossSectionalResearchBatchSnapshot{}, ErrDataAuthorizationDenied
		}
	}
	if err := authorization.Evaluate(current.Policy, authorization.AccessRequest{
		SubjectRef: subjectRef, PurposeCode: purpose, Scopes: scopes, Now: now,
	}); err != nil {
		return app.CrossSectionalResearchBatchSnapshot{}, ErrDataAuthorizationDenied
	}
	return snapshot, nil
}
