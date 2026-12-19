package bootstrap

import (
	"context"
	"errors"
	"testing"
	"time"

	researchapp "example.com/stock-analysis-flow/internal/research/application"
)

type reportInputsStub struct{}

func (reportInputsStub) ReadQuantResults(context.Context, string) ([]ReportQuantResult, error) {
	return nil, nil
}

func (reportInputsStub) ReadEvidence(context.Context, string) (ReportEvidenceInput, error) {
	return ReportEvidenceInput{}, nil
}

type reportResearchStub struct{}

func (reportResearchStub) CreateContext(context.Context, researchapp.CreateContextCommand) (researchapp.ResearchContext, error) {
	return researchapp.ResearchContext{}, errors.New("not used")
}

func (reportResearchStub) GetContext(context.Context, researchapp.ContextReadRequest) (researchapp.ResearchContext, error) {
	return researchapp.ResearchContext{}, errors.New("not used")
}

func (reportResearchStub) BuildNewsConclusion(context.Context, researchapp.BuildNewsConclusionCommand) (researchapp.NewsConclusion, error) {
	return researchapp.NewsConclusion{}, errors.New("not used")
}

func (reportResearchStub) BuildReportConclusion(context.Context, researchapp.BuildReportConclusionCommand) (researchapp.ReportConclusion, error) {
	return researchapp.ReportConclusion{}, errors.New("not used")
}

func TestNewReportProjectorRequiresTrustedComposition(t *testing.T) {
	config := ReportProjectionConfig{
		CallerRef: "service:researchflow", Purpose: "research_analysis", IDs: researchflowTestIDs{},
		NowUTC: func(context.Context) (time.Time, error) { return time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC), nil },
		QuantStageResultTypes: map[string]string{
			"quant.sma20": "indicator", "quant.factor": "factor",
			"quant.trend": "trend", "quant.risk": "risk",
		},
	}
	if _, err := NewReportProjector(nil, reportResearchStub{}, config); err == nil {
		t.Fatal("missing inputs must be rejected")
	}
	if _, err := NewReportProjector(reportInputsStub{}, nil, config); err == nil {
		t.Fatal("missing Research service must be rejected")
	}
	noCaller := config
	noCaller.CallerRef = ""
	if _, err := NewReportProjector(reportInputsStub{}, reportResearchStub{}, noCaller); err == nil {
		t.Fatal("missing trusted caller must be rejected")
	}
	noPurpose := config
	noPurpose.Purpose = " "
	if _, err := NewReportProjector(reportInputsStub{}, reportResearchStub{}, noPurpose); err == nil {
		t.Fatal("missing purpose must be rejected")
	}
	noClock := config
	noClock.NowUTC = nil
	if _, err := NewReportProjector(reportInputsStub{}, reportResearchStub{}, noClock); err == nil {
		t.Fatal("missing database clock must be rejected")
	}
	noIDs := config
	noIDs.IDs = nil
	if _, err := NewReportProjector(reportInputsStub{}, reportResearchStub{}, noIDs); err == nil {
		t.Fatal("missing ID generator must be rejected")
	}
}

func TestNewReportProjectorAssemblesWithoutModel(t *testing.T) {
	projector, err := NewReportProjector(
		reportInputsStub{}, reportResearchStub{},
		ReportProjectionConfig{
			CallerRef: "service:researchflow", Purpose: "research_analysis",
			PITMode: "degraded", IDs: researchflowTestIDs{},
			NowUTC: func(context.Context) (time.Time, error) { return time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC), nil },
			QuantStageResultTypes: map[string]string{
				"quant.sma20": "indicator", "quant.factor": "factor",
				"quant.trend": "trend", "quant.risk": "risk",
			},
		},
	)
	if err != nil {
		t.Fatalf("a model-less deployment must still assemble the projector: %v", err)
	}
	if projector == nil {
		t.Fatal("projector was not returned")
	}
}

type researchflowTestIDs struct{}

func (researchflowTestIDs) NewRef(context.Context, string) (string, error) { return "test_ref", nil }
