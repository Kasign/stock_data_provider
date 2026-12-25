package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/authorization"
	"example.com/stock-analysis-flow/internal/marketdata/snapshotport"
)

type DailyBarsBacktestSnapshotReferences struct {
	SnapshotRef      string
	AuthorizationRef string
}

// DailyBarsBacktestSnapshotCreator 串起同一次 PIT 读取、精确输入构建、不可变存储和授权签发。
type DailyBarsBacktestSnapshotCreator struct {
	reader     app.DailyBarsV2Reader
	repository snapshotport.DailyBarsBacktestSnapshotRepository
	owner      *DataAuthorizationOwner
}

func NewDailyBarsBacktestSnapshotCreator(reader app.DailyBarsV2Reader, repository snapshotport.DailyBarsBacktestSnapshotRepository, owner *DataAuthorizationOwner) (*DailyBarsBacktestSnapshotCreator, error) {
	if reader == nil || repository == nil || owner == nil {
		return nil, errors.New("daily-bars backtest snapshot creator unavailable")
	}
	return &DailyBarsBacktestSnapshotCreator{reader: reader, repository: repository, owner: owner}, nil
}
func (c *DailyBarsBacktestSnapshotCreator) Create(ctx context.Context, query app.DailyBarsQuery, purpose string) (DailyBarsBacktestSnapshotReferences, error) {
	if c == nil || c.reader == nil || c.repository == nil || c.owner == nil || ctx == nil {
		return DailyBarsBacktestSnapshotReferences{}, errors.New("daily-bars backtest snapshot creator unavailable")
	}
	_, caller, _, err := trustedDataPrincipal(ctx)
	if err != nil {
		return DailyBarsBacktestSnapshotReferences{}, err
	}
	read, err := c.reader.GetDailyBarsV2(ctx, query)
	if err != nil {
		return DailyBarsBacktestSnapshotReferences{}, fmt.Errorf("read PIT daily bars for backtest: %w", classifyDailyBarsReadError(err))
	}
	input, err := app.BuildDailyBarsBacktestInput(query, read)
	if err != nil {
		return DailyBarsBacktestSnapshotReferences{}, fmt.Errorf("build full daily-bars backtest input: %w", err)
	}
	snapshot, err := app.BuildDailyBarsBacktestSnapshot(input, caller, purpose)
	if err != nil {
		return DailyBarsBacktestSnapshotReferences{}, fmt.Errorf("build daily-bars backtest snapshot: %w", err)
	}
	if err = c.repository.SaveDailyBarsBacktestSnapshot(ctx, snapshot); err != nil {
		return DailyBarsBacktestSnapshotReferences{}, fmt.Errorf("persist daily-bars backtest snapshot: %w", err)
	}
	authRef, err := c.owner.Issue(ctx, snapshot.Manifest.SnapshotRef, purpose)
	if err != nil {
		return DailyBarsBacktestSnapshotReferences{}, fmt.Errorf("snapshot persisted but authorization was not issued: %w", err)
	}
	return DailyBarsBacktestSnapshotReferences{SnapshotRef: snapshot.Manifest.SnapshotRef, AuthorizationRef: authRef}, nil
}

var ErrAuthorizedDailyBarsBacktestSnapshotUnavailable = errors.New("authorized daily-bars backtest snapshot reader unavailable")

// AuthorizedDailyBarsBacktestSnapshotReader 在 Repository 的同一事务快照上完成授权复核。
type AuthorizedDailyBarsBacktestSnapshotReader struct {
	repository app.DataAuthorizedDailyBarsBacktestRepository
	now        func() time.Time
}

func NewAuthorizedDailyBarsBacktestSnapshotReader(repository app.DataAuthorizedDailyBarsBacktestRepository) (*AuthorizedDailyBarsBacktestSnapshotReader, error) {
	if repository == nil {
		return nil, ErrAuthorizedDailyBarsBacktestSnapshotUnavailable
	}
	return &AuthorizedDailyBarsBacktestSnapshotReader{repository: repository, now: func() time.Time { return time.Now().UTC() }}, nil
}
func (r *AuthorizedDailyBarsBacktestSnapshotReader) Read(ctx context.Context, snapshotRef, authorizationRef, purpose string) (app.DailyBarsBacktestSnapshot, error) {
	if r == nil || r.repository == nil || ctx == nil {
		return app.DailyBarsBacktestSnapshot{}, ErrAuthorizedDailyBarsBacktestSnapshotUnavailable
	}
	_, subject, scopes, err := trustedDataPrincipal(ctx)
	if err != nil {
		return app.DailyBarsBacktestSnapshot{}, err
	}
	decision, snapshot, current, err := r.repository.ReadDataAuthorizedDailyBarsBacktestSnapshot(ctx, authorizationRef, snapshotRef)
	if err != nil {
		return app.DailyBarsBacktestSnapshot{}, err
	}
	var ref dataAuthorizationRef
	if json.Unmarshal(decision.AuthorizationRef, &ref) != nil {
		return app.DailyBarsBacktestSnapshot{}, ErrDataAuthorizationInvalid
	}
	var policySnapshot authorizedDataPolicySnapshot
	if json.Unmarshal(decision.PolicySnapshot, &policySnapshot) != nil {
		return app.DailyBarsBacktestSnapshot{}, ErrDataAuthorizationInvalid
	}
	if ref.SchemaVersion != "1.0.0" || ref.AuthorizationRef != authorizationRef || ref.PolicyOwner != "data" ||
		ref.Decision != "allowed" || ref.ContentLevel != "full" || ref.SubjectRef != subject || ref.ResourceRef != snapshotRef ||
		ref.PurposeCode != purpose || len(ref.Conditions) != 0 || ref.PolicyVersion != current.Version.PolicyVersion ||
		policySnapshot.SchemaVersion != "1.0.0" || policySnapshot.SnapshotRef != ref.PolicyVersion ||
		len(policySnapshot.Policies) != 1 || policySnapshot.Policies[0].PolicyType != authorization.DataAccessPolicyType ||
		policySnapshot.Policies[0].PolicyRef != authorization.DailyBarsV2PolicyRef ||
		policySnapshot.Policies[0].PolicyVersion != current.Version.PolicyVersion || snapshot.Manifest.SnapshotRef != snapshotRef {
		return app.DailyBarsBacktestSnapshot{}, ErrDataAuthorizationDenied
	}
	now := r.now().UTC()
	if ref.ExpiresAt != nil {
		expiry, parseErr := time.Parse(time.RFC3339Nano, *ref.ExpiresAt)
		if parseErr != nil || !now.Before(expiry) {
			return app.DailyBarsBacktestSnapshot{}, ErrDataAuthorizationDenied
		}
	}
	if err := authorization.Evaluate(current.Policy, authorization.AccessRequest{SubjectRef: subject, PurposeCode: purpose, Scopes: scopes, Now: now}); err != nil {
		return app.DailyBarsBacktestSnapshot{}, ErrDataAuthorizationDenied
	}
	return snapshot, nil
}
