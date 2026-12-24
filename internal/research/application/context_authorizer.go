package application

import (
	"context"
	"errors"
	"strings"
	"time"

	researchcontext "example.com/stock-analysis-flow/internal/research/context"
	researchevidence "example.com/stock-analysis-flow/internal/research/evidence"
)

var (
	ErrEvidenceContextAuthorizerUnavailable = errors.New("research: evidence context authorizer is unavailable")
	ErrEvidenceContextAccessDenied          = errors.New("research: context access denied")
)

type evidenceContextAuthorizer struct {
	callerRef          string
	evidence           EvidenceRepository
	evidenceAuthorizer EvidenceAuthorizer
}

// NewEvidenceContextAuthorizer creates the Research-owned Context authorization policy.
// The Root supplies callerRef from a trusted identity and the current Owner Evidence
// authorizer; Research owns the scope, PIT and per-Evidence revalidation rules.
func NewEvidenceContextAuthorizer(
	callerRef string,
	evidence EvidenceRepository,
	evidenceAuthorizer EvidenceAuthorizer,
) (ContextAuthorizer, error) {
	if callerRef == "" || callerRef != strings.TrimSpace(callerRef) ||
		evidence == nil || evidenceAuthorizer == nil {
		return nil, ErrEvidenceContextAuthorizerUnavailable
	}
	return &evidenceContextAuthorizer{
		callerRef: callerRef, evidence: evidence, evidenceAuthorizer: evidenceAuthorizer,
	}, nil
}

func (a *evidenceContextAuthorizer) AuthorizeContext(
	ctx context.Context,
	callerRef string,
	purpose researchevidence.PurposeCode,
	value researchcontext.Context,
) error {
	if a == nil || a.evidence == nil || a.evidenceAuthorizer == nil || ctx == nil ||
		strings.TrimSpace(callerRef) == "" || callerRef != a.callerRef ||
		!validEvidenceContextPurpose(purpose) ||
		value.SchemaVersion != researchcontext.SchemaVersion ||
		value.SystemAsOf.IsZero() || !hasZeroUTCOffset(value.SystemAsOf) {
		return NewAuthorizationError(AuthorizationDenied, ErrEvidenceContextAccessDenied)
	}
	if err := ctx.Err(); err != nil {
		return NewAuthorizationError(AuthorizationTimeout, err)
	}
	for _, section := range value.SectionRefs {
		if !section.Included {
			continue
		}
		if section.SourceOwner != researchcontext.SourceOwnerNews ||
			!section.SystemAsOf.Equal(value.SystemAsOf) || len(section.EvidenceRefs) == 0 {
			return NewAuthorizationError(AuthorizationDenied, ErrEvidenceContextAccessDenied)
		}
		for _, ref := range section.EvidenceRefs {
			record, err := a.evidence.Get(ctx, ref)
			if err != nil {
				return NewAuthorizationError(AuthorizationUnavailable, err)
			}
			if record.EvidenceID != ref || !record.SystemAsOf.Equal(value.SystemAsOf) {
				return NewAuthorizationError(AuthorizationDenied, ErrEvidenceContextAccessDenied)
			}
			if err := a.evidenceAuthorizer.AuthorizeEvidence(ctx, callerRef, purpose, record); err != nil {
				return err
			}
		}
	}
	return nil
}

func validEvidenceContextPurpose(purpose researchevidence.PurposeCode) bool {
	return purpose == researchevidence.PurposeResearchAnalysis || purpose == researchevidence.PurposeRiskReview
}

// hasZeroUTCOffset 只检查实际时区偏移，避免把等价 UTC 时刻误判为非法。
func hasZeroUTCOffset(value time.Time) bool {
	_, offset := value.Zone()
	return offset == 0
}
