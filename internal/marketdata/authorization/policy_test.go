package authorization

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestEvaluateRequiresExplicitSubjectPurposeAndScope(t *testing.T) {
	now := time.Date(2026, 11, 23, 9, 0, 0, 0, time.UTC)
	expiresAt := now.Add(time.Hour)
	policy := DataAccessPolicy{
		SchemaVersion:   DataAccessPolicySchemaVersion,
		Status:          PolicyApproved,
		AllowedSubjects: []string{"principal:service:researchflow"},
		AllowedPurposes: []string{"research_analysis"},
		RequiredScopes:  []string{"data:read"},
		EffectiveAt:     now.Add(-time.Hour),
		ExpiresAt:       &expiresAt,
	}
	request := AccessRequest{
		SubjectRef:  "principal:service:researchflow",
		PurposeCode: "research_analysis",
		Scopes:      []string{"data:read"},
		Now:         now,
	}
	if err := Evaluate(policy, request); err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	request.SubjectRef = "principal:service:other"
	if !errors.Is(Evaluate(policy, request), ErrPolicyDenied) {
		t.Fatal("different subject must be denied")
	}
	request.SubjectRef = "principal:service:researchflow"
	request.Scopes = nil
	if !errors.Is(Evaluate(policy, request), ErrPolicyDenied) {
		t.Fatal("missing required scope must be denied")
	}
	request.Scopes = []string{"data:read"}
	request.Now = *policy.ExpiresAt
	if !errors.Is(Evaluate(policy, request), ErrPolicyDenied) {
		t.Fatal("now == expires_at must be denied")
	}
}

func TestValidatePolicyRejectsEmptyAllowListsAndUnsortedValues(t *testing.T) {
	now := time.Now().UTC()
	policy := DataAccessPolicy{
		SchemaVersion:   DataAccessPolicySchemaVersion,
		Status:          PolicyApproved,
		AllowedSubjects: []string{"principal:owner"},
		AllowedPurposes: []string{"research_analysis"},
		RequiredScopes:  []string{"data:read"},
		EffectiveAt:     now,
	}
	if err := ValidatePolicy(policy); err != nil {
		t.Fatal(err)
	}
	policy.AllowedSubjects = nil
	if !errors.Is(ValidatePolicy(policy), ErrPolicyInvalid) {
		t.Fatal("empty subjects must not create an implicit allow-all policy")
	}
	policy.AllowedSubjects = []string{"principal:owner"}
	policy.AllowedPurposes = []string{"risk_review", "research_analysis"}
	if !errors.Is(ValidatePolicy(policy), ErrPolicyInvalid) {
		t.Fatal("purpose codes must be sorted")
	}
}

func TestValidDataPolicyRefRegistersOrderBookDataClass(t *testing.T) {
	for _, ref := range []string{DailyBarsV2PolicyRef, SecurityStatusFactsPolicyRef, OrderBookFactsPolicyRef, CrossSectionalResearchPolicyRef} {
		if !ValidDataPolicyRef(ref) {
			t.Fatalf("registered data-class policy ref %q was rejected", ref)
		}
	}
	if ValidDataPolicyRef("unknown-access") {
		t.Fatal("unknown data-class policy ref must stay closed")
	}
}


func TestDecodePolicyVersionForCrossSectionalResearch(t *testing.T) {
	now := time.Date(2026, 12, 27, 8, 0, 0, 0, time.UTC)
	payload, err := json.Marshal(DataAccessPolicy{
		SchemaVersion:   DataAccessPolicySchemaVersion,
		Status:          PolicyApproved,
		AllowedSubjects: []string{"principal:service:quant"},
		AllowedPurposes: []string{"quant_analysis"},
		RequiredScopes:  []string{"data:read"},
		EffectiveAt:     now.Add(-time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(payload)
	version := PolicyVersion{
		PolicyType:    DataAccessPolicyType,
		PolicyRef:     CrossSectionalResearchPolicyRef,
		PolicyVersion: "research-v1",
		Payload:       payload,
		PayloadHash:   hex.EncodeToString(sum[:]),
		CreatedAt:     now,
	}
	if _, err := DecodePolicyVersionFor(version, CrossSectionalResearchPolicyRef); err != nil {
		t.Fatalf("cross-sectional policy should decode under its own ref: %v", err)
	}
	if _, err := DecodePolicyVersionFor(version, DailyBarsV2PolicyRef); !errors.Is(err, ErrPolicyInvalid) {
		t.Fatalf("cross-sectional policy must not decode as daily-bars policy, got %v", err)
	}
}
