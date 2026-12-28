package stage

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFactorResearchStageOutputValidatesStableResultAssociationOnly(t *testing.T) {
	raw := json.RawMessage(`{"schema_version":"1.0.0","result_id":"quant_result:sha256:` + strings.Repeat("a", 64) + `","result_type":"factor_research","payload_schema_version":"3.0.0","snapshot_ref":"snapshot_ref_1"}`)
	if err := ValidateFactorResearchStageOutputJSON(raw); err != nil {
		t.Fatalf("valid stable result association rejected: %v", err)
	}
	withPayload := json.RawMessage(`{"schema_version":"1.0.0","result_id":"quant_result:sha256:` + strings.Repeat("a", 64) + `","result_type":"factor_research","payload_schema_version":"3.0.0","snapshot_ref":"snapshot_ref_1","payload":{"rank_ic":"0.5"}}`)
	if err := ValidateFactorResearchStageOutputJSON(withPayload); err == nil {
		t.Fatal("Stage Output must not duplicate the Quant research payload")
	}
}

func TestFactorResearchSeriesStageOutputValidatesParentBatchAssociationOnly(t *testing.T) {
	raw := json.RawMessage(`{"schema_version":"1.0.0","result_id":"quant_result:sha256:` + strings.Repeat("b", 64) + `","result_type":"factor_research_series","payload_schema_version":"1.0.0","batch_snapshot_ref":"batch_snapshot_ref_1"}`)
	if err := ValidateFactorResearchSeriesStageOutputJSON(raw); err != nil {
		t.Fatalf("valid batch result association rejected: %v", err)
	}
	withDecisions := json.RawMessage(`{"schema_version":"1.0.0","result_id":"quant_result:sha256:` + strings.Repeat("b", 64) + `","result_type":"factor_research_series","payload_schema_version":"1.0.0","batch_snapshot_ref":"batch_snapshot_ref_1","decisions":[]}`)
	if err := ValidateFactorResearchSeriesStageOutputJSON(withDecisions); err == nil {
		t.Fatal("Stage Output must not duplicate the Quant series payload")
	}
}

func TestFactorResearchQualitySummariesValidateManifestAndMetricStatuses(t *testing.T) {
	single := json.RawMessage(`{"schema_version":"1.0.0","quality_status":"degraded","result_status":"insufficient_data","rank_ic_status":"insufficient_sample","group_return_status":"completed","sample_count":2,"excluded_count":1}`)
	if err := ValidateFactorResearchQualitySummaryJSON(single); err != nil {
		t.Fatalf("valid single-date quality summary rejected: %v", err)
	}
	series := json.RawMessage(`{"schema_version":"1.0.0","quality_status":"valid","result_status":"completed","decision_count":5,"ic_sample_count":4}`)
	if err := ValidateFactorResearchSeriesQualitySummaryJSON(series); err != nil {
		t.Fatalf("valid series quality summary rejected: %v", err)
	}
	invalid := json.RawMessage(`{"schema_version":"1.0.0","quality_status":"valid","result_status":"completed","decision_count":2,"ic_sample_count":3}`)
	if err := ValidateFactorResearchSeriesQualitySummaryJSON(invalid); err == nil {
		t.Fatal("IC sample count greater than decision count was accepted")
	}
}
