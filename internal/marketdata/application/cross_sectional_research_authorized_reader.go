package application

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/authorization"
)

// AuthorizedCrossSectionalResearchSnapshotReader 在同一仓储事务后复核主体、用途、有效期和当前策略。
type AuthorizedCrossSectionalResearchSnapshotReader struct {
	repository app.DataAuthorizedCrossSectionalResearchRepository
	now        func() time.Time
}

var ErrAuthorizedCrossSectionalResearchSnapshotUnavailable = errors.New("authorized cross-sectional research snapshot reader unavailable")

func NewAuthorizedCrossSectionalResearchSnapshotReader(
	repository app.DataAuthorizedCrossSectionalResearchRepository,
) (*AuthorizedCrossSectionalResearchSnapshotReader, error) {
	if repository == nil {
		return nil, ErrAuthorizedCrossSectionalResearchSnapshotUnavailable
	}
	return &AuthorizedCrossSectionalResearchSnapshotReader{
		repository: repository, now: func() time.Time { return time.Now().UTC() },
	}, nil
}

// Read 只有当独立横截面策略、授权主体和快照内容全部匹配时才返回 Payload。
func (r *AuthorizedCrossSectionalResearchSnapshotReader) Read(
	ctx context.Context, snapshotRef, authorizationRef, purpose string,
) (app.CrossSectionalResearchSnapshot, error) {
	if r == nil || r.repository == nil || ctx == nil {
		return app.CrossSectionalResearchSnapshot{}, ErrAuthorizedCrossSectionalResearchSnapshotUnavailable
	}
	_, subjectRef, scopes, err := trustedDataPrincipal(ctx)
	if err != nil {
		return app.CrossSectionalResearchSnapshot{}, err
	}
	decision, snapshot, current, err := r.repository.ReadDataAuthorizedCrossSectionalResearchSnapshot(ctx, authorizationRef, snapshotRef)
	if err != nil {
		return app.CrossSectionalResearchSnapshot{}, err
	}
	var ref dataAuthorizationRef
	if err := json.Unmarshal(decision.AuthorizationRef, &ref); err != nil {
		return app.CrossSectionalResearchSnapshot{}, ErrDataAuthorizationInvalid
	}
	var policySnapshot authorizedDataPolicySnapshot
	if err := json.Unmarshal(decision.PolicySnapshot, &policySnapshot); err != nil {
		return app.CrossSectionalResearchSnapshot{}, ErrDataAuthorizationInvalid
	}
	if ref.SchemaVersion != "1.0.0" || ref.AuthorizationRef != authorizationRef ||
		ref.PolicyOwner != "data" || ref.Decision != "allowed" || ref.ContentLevel != "full" ||
		ref.SubjectRef != subjectRef || ref.ResourceRef != snapshotRef || ref.PurposeCode != purpose ||
		len(ref.Conditions) != 0 || ref.PolicyVersion != current.Version.PolicyVersion ||
		policySnapshot.SchemaVersion != "1.0.0" || policySnapshot.SnapshotRef != ref.PolicyVersion ||
		len(policySnapshot.Policies) != 1 ||
		policySnapshot.Policies[0].PolicyType != authorization.DataAccessPolicyType ||
		policySnapshot.Policies[0].PolicyRef != authorization.CrossSectionalResearchPolicyRef ||
		policySnapshot.Policies[0].PolicyVersion != current.Version.PolicyVersion ||
		snapshot.Manifest.SnapshotRef != snapshotRef {
		return app.CrossSectionalResearchSnapshot{}, ErrDataAuthorizationDenied
	}
	now := r.now().UTC()
	if ref.ExpiresAt != nil {
		expiresAt, parseErr := time.Parse(time.RFC3339Nano, *ref.ExpiresAt)
		if parseErr != nil || !now.Before(expiresAt) {
			return app.CrossSectionalResearchSnapshot{}, ErrDataAuthorizationDenied
		}
	}
	if err := authorization.Evaluate(current.Policy, authorization.AccessRequest{
		SubjectRef: subjectRef, PurposeCode: purpose, Scopes: scopes, Now: now,
	}); err != nil {
		return app.CrossSectionalResearchSnapshot{}, ErrDataAuthorizationDenied
	}
	return snapshot, nil
}
