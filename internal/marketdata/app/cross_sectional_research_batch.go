package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/gowebpki/jcs"
)

const (
	CrossSectionalResearchBatchPayloadKind           = "cross_sectional_research_panel_batch"
	CrossSectionalResearchBatchManifestSchemaVersion = "1.0.0"
	CrossSectionalResearchBatchSchemaVersion         = "1.1.0"
	MaxCrossSectionalResearchBatchSize               = 500
)

// CrossSectionalResearchBatchPayload 是 Data 自有的批次父级 Payload。
// 子快照完整嵌入父级内容，批次只需保存和授权一个父级引用。
type CrossSectionalResearchBatchPayload struct {
	SchemaVersion      string                           `json:"schema_version"`
	PayloadKind        string                           `json:"payload_kind"`
	CallerRef          string                           `json:"caller_ref"`
	PurposeCode        string                           `json:"purpose_code"`
	ResearchSystemAsOf string                           `json:"research_system_as_of"`
	TradingCalendarRef string                           `json:"trading_calendar_ref"`
	Snapshots          []CrossSectionalResearchSnapshot `json:"snapshots"`
	QualityStatus      QualityStatus                    `json:"quality_status"`
	Warnings           []string                         `json:"warnings"`
}

// CrossSectionalResearchBatchSnapshot 是整个批次唯一的不可变引用及内容指纹。
type CrossSectionalResearchBatchSnapshot struct {
	SnapshotRef         string
	ManifestFingerprint string
	PayloadFingerprint  string
	Payload             CrossSectionalResearchBatchPayload
}

// Validate 检查批次身份、日期顺序、统一研究截止时间和共享交易日历。
func (p CrossSectionalResearchBatchPayload) Validate() error {
	if p.SchemaVersion != CrossSectionalResearchBatchSchemaVersion ||
		p.PayloadKind != CrossSectionalResearchBatchPayloadKind ||
		!validDailyBarsCloseSeriesNonBlank(p.CallerRef) ||
		!validDailyBarsCloseSeriesPurpose(p.PurposeCode) ||
		!validCanonicalCloseSeriesUTC(p.ResearchSystemAsOf) ||
		!validDailyBarsCloseSeriesNonBlank(p.TradingCalendarRef) ||
		len(p.Snapshots) < 2 || len(p.Snapshots) > MaxCrossSectionalResearchBatchSize ||
		(p.QualityStatus != QualityValid && p.QualityStatus != QualityDegraded) {
		return errors.New("cross-sectional research batch identity or size is invalid")
	}
	first := p.Snapshots[0].Payload
	previousDate := ""
	degraded := false
	for index, child := range p.Snapshots {
		if err := child.Verify(); err != nil {
			return fmt.Errorf("batch child %d is invalid: %w", index, err)
		}
		if child.Manifest.CallerRef != p.CallerRef || child.Manifest.PurposeCode != p.PurposeCode ||
			child.Manifest.ResearchSystemAsOf != p.ResearchSystemAsOf ||
			child.Payload.TradingCalendarRef != p.TradingCalendarRef ||
			(previousDate != "" && child.Payload.DecisionDate <= previousDate) {
			return fmt.Errorf("batch child %d does not match batch identity, calendar or date order", index)
		}
		if child.Payload.HistoryStartDate != first.HistoryStartDate ||
			child.Payload.FeatureAdjustmentBasis != first.FeatureAdjustmentBasis ||
			child.Payload.OutcomeAdjustmentBasis != first.OutcomeAdjustmentBasis ||
			child.Payload.UniverseKind != first.UniverseKind ||
			child.Payload.UniverseComplete != first.UniverseComplete ||
			child.Payload.ExpectedMemberCount != first.ExpectedMemberCount ||
			len(child.Payload.Securities) != len(first.Securities) {
			return fmt.Errorf("batch child %d does not share the batch history, universe or adjustment scope", index)
		}
		for memberIndex, member := range child.Payload.Securities {
			if member.Membership.Symbol != first.Securities[memberIndex].Membership.Symbol {
				return fmt.Errorf("batch child %d changes explicit universe membership order", index)
			}
		}
		previousDate = child.Payload.DecisionDate
		if child.Payload.QualityStatus != QualityValid {
			degraded = true
		}
	}
	if degraded && p.QualityStatus != QualityDegraded {
		return errors.New("batch quality must be degraded when any child is degraded")
	}
	if _, err := canonicalDailyBarsCloseSeriesStringSet(p.Warnings); err != nil {
		return err
	}
	return nil
}

// BuildCrossSectionalResearchBatchSnapshot 根据已完成的子快照构建父级指纹。
func BuildCrossSectionalResearchBatchSnapshot(payload CrossSectionalResearchBatchPayload) (CrossSectionalResearchBatchSnapshot, error) {
	if err := payload.Validate(); err != nil {
		return CrossSectionalResearchBatchSnapshot{}, err
	}
	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		return CrossSectionalResearchBatchSnapshot{}, err
	}
	canonicalPayload, err := jcs.Transform(payloadJSON)
	if err != nil {
		return CrossSectionalResearchBatchSnapshot{}, err
	}
	payloadSum := sha256.Sum256(canonicalPayload)
	payloadFingerprint := hex.EncodeToString(payloadSum[:])
	manifestJSON, err := crossSectionalResearchBatchManifestJSON(payload, payloadFingerprint)
	if err != nil {
		return CrossSectionalResearchBatchSnapshot{}, err
	}
	canonicalManifest, err := jcs.Transform(manifestJSON)
	if err != nil {
		return CrossSectionalResearchBatchSnapshot{}, err
	}
	manifestSum := sha256.Sum256(canonicalManifest)
	manifestFingerprint := hex.EncodeToString(manifestSum[:])
	refJSON, err := json.Marshal(struct {
		ManifestFingerprint string `json:"manifest_fingerprint"`
		PayloadFingerprint  string `json:"payload_fingerprint"`
	}{manifestFingerprint, payloadFingerprint})
	if err != nil {
		return CrossSectionalResearchBatchSnapshot{}, err
	}
	canonicalRef, err := jcs.Transform(refJSON)
	if err != nil {
		return CrossSectionalResearchBatchSnapshot{}, err
	}
	refSum := sha256.Sum256(canonicalRef)
	return CrossSectionalResearchBatchSnapshot{
		SnapshotRef:         dailyBarsCloseSeriesSnapshotRefPrefix + hex.EncodeToString(refSum[:]),
		ManifestFingerprint: manifestFingerprint, PayloadFingerprint: payloadFingerprint, Payload: payload,
	}, nil
}

// Verify 在读取时重算父级和子级指纹，防止批次内容被替换。
func (s CrossSectionalResearchBatchSnapshot) Verify() error {
	rebuilt, err := BuildCrossSectionalResearchBatchSnapshot(s.Payload)
	if err != nil {
		return err
	}
	if s.SnapshotRef != rebuilt.SnapshotRef || s.ManifestFingerprint != rebuilt.ManifestFingerprint ||
		s.PayloadFingerprint != rebuilt.PayloadFingerprint {
		return errors.New("cross-sectional research batch fingerprint mismatch")
	}
	return nil
}

func crossSectionalResearchBatchManifestJSON(payload CrossSectionalResearchBatchPayload, payloadFingerprint string) ([]byte, error) {
	return json.Marshal(struct {
		SchemaVersion      string `json:"schema_version"`
		CallerRef          string `json:"caller_ref"`
		PurposeCode        string `json:"purpose_code"`
		ResearchSystemAsOf string `json:"research_system_as_of"`
		TradingCalendarRef string `json:"trading_calendar_ref"`
		FirstDecisionDate  string `json:"first_decision_date"`
		LastDecisionDate   string `json:"last_decision_date"`
		PayloadFingerprint string `json:"payload_fingerprint"`
	}{
		CrossSectionalResearchBatchManifestSchemaVersion, payload.CallerRef, payload.PurposeCode,
		payload.ResearchSystemAsOf, payload.TradingCalendarRef,
		payload.Snapshots[0].Payload.DecisionDate,
		payload.Snapshots[len(payload.Snapshots)-1].Payload.DecisionDate, payloadFingerprint,
	})
}
