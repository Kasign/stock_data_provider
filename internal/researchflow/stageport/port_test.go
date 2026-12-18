package stageport

import (
	"strings"
	"testing"
)

const valid64Hex = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestValidateSnapshotMatchesInternalInventoryRules(t *testing.T) {
	tests := []struct {
		name      string
		snapshot  ResourcePolicySnapshot
		wantValid bool
	}{
		{
			name: "provider policy valid",
			snapshot: ResourcePolicySnapshot{
				PolicyRef:            NewsSearchConfiguredProvidersRef,
				PolicyFingerprint:    valid64Hex,
				AllowedProviderCodes: []string{"rss", "tavily"},
			},
			wantValid: true,
		},
		{
			name: "unknown policy ref rejected",
			snapshot: ResourcePolicySnapshot{
				PolicyRef:            "unknown@1.0.0",
				PolicyFingerprint:    valid64Hex,
				AllowedProviderCodes: []string{"tavily"},
			},
			wantValid: false,
		},
		{
			name: "empty fingerprint rejected",
			snapshot: ResourcePolicySnapshot{
				PolicyRef:            NewsSearchConfiguredProvidersRef,
				AllowedProviderCodes: []string{"tavily"},
			},
			wantValid: false,
		},
		{
			name: "unsorted provider codes rejected",
			snapshot: ResourcePolicySnapshot{
				PolicyRef:            NewsSearchConfiguredProvidersRef,
				PolicyFingerprint:    valid64Hex,
				AllowedProviderCodes: []string{"tavily", "rss"},
			},
			wantValid: false,
		},
		{
			name: "duplicate provider codes rejected",
			snapshot: ResourcePolicySnapshot{
				PolicyRef:            NewsSearchConfiguredProvidersRef,
				PolicyFingerprint:    valid64Hex,
				AllowedProviderCodes: []string{"tavily", "tavily"},
			},
			wantValid: false,
		},
		{
			name: "invalid provider code format rejected",
			snapshot: ResourcePolicySnapshot{
				PolicyRef:            NewsSearchConfiguredProvidersRef,
				PolicyFingerprint:    valid64Hex,
				AllowedProviderCodes: []string{"BadCode"},
			},
			wantValid: false,
		},
		{
			name: "source endpoints in provider policy rejected",
			snapshot: ResourcePolicySnapshot{
				PolicyRef:                 NewsSearchConfiguredProvidersRef,
				PolicyFingerprint:         valid64Hex,
				AllowedProviderCodes:      []string{"tavily"},
				AllowedSourceEndpointRefs: []string{"src/" + valid64Hex},
			},
			wantValid: false,
		},
		{
			name: "feed policy valid",
			snapshot: ResourcePolicySnapshot{
				PolicyRef:                 NewsFeedConfiguredSourcesRef,
				PolicyFingerprint:         valid64Hex,
				AllowedSourceEndpointRefs: []string{"source/feed@" + valid64Hex},
			},
			wantValid: true,
		},
		{
			name: "report composite policy valid",
			snapshot: ResourcePolicySnapshot{
				PolicyRef:                 ReportResearchCompositeRef,
				PolicyFingerprint:         valid64Hex,
				AllowedProviderCodes:      []string{"eastmoney"},
				AllowedSourceEndpointRefs: []string{"source/feed@" + valid64Hex},
			},
			wantValid: true,
		},
		{
			name: "report composite policy missing feed endpoints rejected",
			snapshot: ResourcePolicySnapshot{
				PolicyRef:            ReportResearchCompositeRef,
				PolicyFingerprint:    valid64Hex,
				AllowedProviderCodes: []string{"eastmoney"},
			},
			wantValid: false,
		},
		{
			name: "report composite policy missing DailyBars providers rejected",
			snapshot: ResourcePolicySnapshot{
				PolicyRef:                 ReportResearchCompositeRef,
				PolicyFingerprint:         valid64Hex,
				AllowedSourceEndpointRefs: []string{"source/feed@" + valid64Hex},
			},
			wantValid: false,
		},
		{
			name: "report composite policy rejects unsorted source refs",
			snapshot: ResourcePolicySnapshot{
				PolicyRef:                 ReportResearchCompositeRef,
				PolicyFingerprint:         valid64Hex,
				AllowedProviderCodes:      []string{"eastmoney"},
				AllowedSourceEndpointRefs: []string{"source/z@" + valid64Hex, "source/a@" + valid64Hex},
			},
			wantValid: false,
		},
		{
			name: "feed policy without endpoints rejected",
			snapshot: ResourcePolicySnapshot{
				PolicyRef:         NewsFeedConfiguredSourcesRef,
				PolicyFingerprint: valid64Hex,
			},
			wantValid: false,
		},
		{
			name: "feed policy with provider codes rejected",
			snapshot: ResourcePolicySnapshot{
				PolicyRef:                 NewsFeedConfiguredSourcesRef,
				PolicyFingerprint:         valid64Hex,
				AllowedProviderCodes:      []string{"tavily"},
				AllowedSourceEndpointRefs: []string{"source/feed@" + valid64Hex},
			},
			wantValid: false,
		},
		{
			name: "feed policy over endpoint limit rejected",
			snapshot: func() ResourcePolicySnapshot {
				refs := make([]string, maxSourceEndpointRefs+1)
				for i := range refs {
					suffix := strings.Repeat("0", 5) + strings.Repeat(string(rune('a'+i/26)), 1) + string(rune('a'+i%26))
					refs[i] = "source-" + strings.Repeat("a", 6) + "/n" + suffix + "@" + valid64Hex
				}
				return ResourcePolicySnapshot{
					PolicyRef:                 NewsFeedConfiguredSourcesRef,
					PolicyFingerprint:         valid64Hex,
					AllowedSourceEndpointRefs: refs,
				}
			}(),
			wantValid: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateSnapshot(tt.snapshot)
			if tt.wantValid && err != nil {
				t.Fatalf("expected valid snapshot, got %v", err)
			}
			if !tt.wantValid && err == nil {
				t.Fatal("expected invalid snapshot, got nil error")
			}
		})
	}
}

func TestStatusStringsMatchFrozenEnums(t *testing.T) {
	statuses := map[string]string{
		"succeeded":      string(AttemptSucceeded),
		"degraded":       string(AttemptDegraded),
		"failed":         string(AttemptFailed),
		"timed_out":      string(AttemptTimedOut),
		"cancelled":      string(AttemptCancelled),
		"retry_wait":     string(StageRetryWait),
		"stage_degraded": string(StageDegraded),
	}
	for want, got := range statuses {
		if want == "stage_degraded" {
			if got != "degraded" {
				t.Fatalf("StageDegraded = %q, want degraded", got)
			}
			continue
		}
		if want != got {
			t.Fatalf("status = %q, want %q", got, want)
		}
	}
}

func TestProviderResultFieldsAreProtocolOwned(t *testing.T) {
	result := ProviderResult{
		OutputType:     "news.search_candidates",
		SchemaVersion:  "1.0.0",
		Payload:        []byte(`{"status":"success"}`),
		QualitySummary: []byte(`{"quality_status":"valid"}`),
		DiagnosticRefs: []string{"diag-1"},
	}
	if result.OutputType == "" || result.SchemaVersion == "" || len(result.Payload) == 0 ||
		len(result.QualitySummary) == 0 || len(result.DiagnosticRefs) == 0 {
		t.Fatalf("ProviderResult fields not preserved: %+v", result)
	}
}
