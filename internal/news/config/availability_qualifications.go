package config

import (
	"fmt"
	"time"

	"example.com/stock-analysis-flow/internal/news/app"
	"example.com/stock-analysis-flow/internal/news/domain"
)

const (
	cninfoDisclosureSampleHash  = "ecd135102d8d1b2726c6348835df76fa4b90f0b1cdaf9e1f56765bbce9c30d01"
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

func defaultAvailabilityQualifications(sources []FeedSource) ([]app.AvailabilitySourceQualification, error) {
	result := make([]app.AvailabilitySourceQualification, 0, len(sources))
	effectiveAt, _ := time.Parse(time.RFC3339, cninfoDisclosureEffectiveAt)
	for _, source := range sources {
		if source.SourceID != "cninfo" || source.ProviderCode != "cninfo" ||
			source.EndpointPolicy == nil || source.EndpointPolicyVersionID == "" {
			continue
		}
		qualification := app.AvailabilitySourceQualification{
			QualificationRef:              "availability-qualification-" + source.EndpointID + "-v2",
			SourceID:                      source.SourceID,
			EndpointID:                    source.EndpointID,
			ProviderCode:                  source.ProviderCode,
			SourcePolicyVersionID:         source.SourcePolicyVersionID,
			EndpointPolicyVersionID:       source.EndpointPolicyVersionID,
			ProviderOutputPolicyRef:       source.ProviderOutputPolicyRef,
			ProviderOutputPolicyVersionID: source.ProviderOutputPolicyVersionID,
			FieldPath:                     "announcements.announcementTime",
			ParserVersion:                 "cninfo-disclosure-date-conservative-v1",
			ReviewRuleVersion:             "cninfo-disclosure-review-v1",
			DeclaredTimezoneOrOffset:      "+08:00",
			AllowedPrecisions:             []domain.AvailabilityTimePrecision{domain.AvailabilityTimePrecisionDisclosureBoundary},
			OfficialSemanticsRef:          "CSRC指定法定披露渠道：announcementTime为披露日",
			DateBoundarySemanticsRef:      "DEC-PLAT-002-073:disclosure-date-end-of-day-v1",
			EndpointAuthorizationRef:      "personal-use:cninfo-official-api",
			VersionBindingRef:             "NEWS-CTR-001 1.19.1 sample " + cninfoDisclosureSampleHash,
			// 当前只有公告披露日样本，没有证明公告正文/附件版本不可变的源端证据。
			// 因此即使日期字段语义已审核，也不能将其升级为具体内容版本的 PIT 证明。
			VersionBindingVerified: false,
			RawResponseSampleHash:  cninfoDisclosureSampleHash,
			Status:                        app.AvailabilitySourceQualificationQualified,
			EffectiveAt:                   effectiveAt.UTC(),
		}
		if err := qualification.Validate(); err != nil {
			return nil, fmt.Errorf("invalid built-in CNINFO availability qualification %q: %w", qualification.QualificationRef, err)
		}
		result = append(result, qualification)
	}
	return result, nil
}

func validateQualificationBindings(
	sources []FeedSource,
	policies []ProviderOutputPolicyRegistration,
	qualifications []app.AvailabilitySourceQualification,
) error {
	for _, qualification := range qualifications {
		var matched *FeedSource
		for index := range sources {
			source := &sources[index]
			if source.SourceID == qualification.SourceID &&
				source.EndpointID == qualification.EndpointID &&
				source.SourcePolicyVersionID == qualification.SourcePolicyVersionID &&
				source.EndpointPolicyVersionID == qualification.EndpointPolicyVersionID &&
				source.ProviderCode == qualification.ProviderCode &&
				source.ProviderOutputPolicyRef == qualification.ProviderOutputPolicyRef &&
				source.ProviderOutputPolicyVersionID == qualification.ProviderOutputPolicyVersionID {
				matched = source
				break
			}
		}
		if matched == nil || matched.EndpointPolicy == nil {
			return fmt.Errorf("built-in News qualification %q has no matching Feed endpoint", qualification.QualificationRef)
		}
		if !containsMetadataField(matched.SourcePolicy.AllowedMetadataFields, qualification.FieldPath) ||
			!containsMetadataField(matched.EndpointPolicy.AllowedMetadataFields, qualification.FieldPath) {
			return fmt.Errorf("built-in News qualification %q field is not authorized by source and endpoint policies", qualification.QualificationRef)
		}
		providerMatched := false
		for _, policy := range policies {
			if policy.ProviderCode == qualification.ProviderCode &&
				policy.PolicyRef == qualification.ProviderOutputPolicyRef &&
				policy.PolicyVersion == qualification.ProviderOutputPolicyVersionID {
				providerMatched = containsMetadataField(policy.Policy.AllowedMetadataFields, qualification.FieldPath)
				break
			}
		}
		if !providerMatched {
			return fmt.Errorf("built-in News qualification %q field is not authorized by Provider policy", qualification.QualificationRef)
		}
	}
	return nil
}

func containsMetadataField(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
