package app

import "testing"

func TestCrossSectionalResearchPayloadRejectsUnsupportedUniverseAndMissingIdentity(t *testing.T) {
	payload := CrossSectionalResearchPayload{
		SchemaVersion: CrossSectionalResearchPayloadSchemaVersion,
		PayloadKind: CrossSectionalResearchPayloadKind,
		UniverseKind: "all_a_shares",
		UniverseComplete: true,
		ExpectedMemberCount: 1,
		Securities: []CrossSectionalResearchSecurity{{Membership: CrossSectionalResearchMembership{Symbol:"600000"}}},
	}
	if err := payload.Validate(); err == nil {
		t.Fatal("unsupported all-A universe and incomplete identity must be rejected")
	}
}

func TestCrossSectionalResearchPayloadFingerprintRequiresValidPayload(t *testing.T) {
	if _, err := FingerprintCrossSectionalResearchPayload(CrossSectionalResearchPayload{}); err == nil {
		t.Fatal("invalid payload must not receive a content fingerprint")
	}
}
