package config

import (
	"time"

	"example.com/stock-analysis-flow/internal/news/app"
	"example.com/stock-analysis-flow/internal/news/domain"
)

const (
	cninfoDisclosureSampleHash = "ecd135102d8d1b2726c6348835df76fa4b90f0b1cdaf9e1f56765bbce9c30d01"
	cninfoDisclosureEffectiveAt = "2026-11-27T00:00:00Z"
)

// AvailabilityQualifications returns a defensive copy of the built-in CNINFO
// disclosure-date semantics. Deployment configuration must not redefine PIT evidence.
func (c Config) AvailabilityQualifications() []app.AvailabilitySourceQualification {
	out := make([]app.AvailabilitySourceQualification, len(c.availabilityQualifications))
	for i, value := range c.availabilityQualifications {
		out[i] = value.Clone()
	}
	return out
}

func defaultAvailabilityQualifications(sources []FeedSource) []app.AvailabilitySourceQualification {
	result := make([]app.AvailabilitySourceQualification, 0, len(sources))
	effectiveAt, _ := time.Parse(time.RFC3339, cninfoDisclosureEffectiveAt)
	for _, source := range sources {
		if source.SourceID != "cninfo" || source.ProviderCode != "cninfo" ||
			source.EndpointPolicy == nil || source.EndpointPolicyVersionID == "" {
			continue
		}
		qualification := app.AvailabilitySourceQualification{
			QualificationRef: "availability-qualification-" + source.EndpointID + "-v1",
			SourceID: source.SourceID,
			EndpointID: source.EndpointID,
			ProviderCode: source.ProviderCode,
			SourcePolicyVersionID: source.SourcePolicyVersionID,
			EndpointPolicyVersionID: source.EndpointPolicyVersionID,
			ProviderOutputPolicyRef: source.ProviderOutputPolicyRef,
			ProviderOutputPolicyVersionID: source.ProviderOutputPolicyVersionID,
			FieldPath: "announcements.announcementTime",
			ParserVersion: "cninfo-disclosure-date-conservative-v1",
			ReviewRuleVersion: "cninfo-disclosure-review-v1",
			DeclaredTimezoneOrOffset: "+08:00",
			AllowedPrecisions: []domain.AvailabilityTimePrecision{domain.AvailabilityTimePrecisionDisclosureBoundary},
			OfficialSemanticsRef: "CSRC指定法定披露渠道：announcementTime为披露日",
			DateBoundarySemanticsRef: "DEC-PLAT-002-073:disclosure-date-end-of-day-v1",
			EndpointAuthorizationRef: "personal-use:cninfo-official-api",
			VersionBindingRef: "NEWS-CTR-001 1.19.1 sample " + cninfoDisclosureSampleHash,
			RawResponseSampleHash: cninfoDisclosureSampleHash,
			Status: app.AvailabilitySourceQualificationQualified,
			EffectiveAt: effectiveAt.UTC(),
		}
		if qualification.Validate() == nil {
			result = append(result, qualification)
		}
	}
	return result
}
