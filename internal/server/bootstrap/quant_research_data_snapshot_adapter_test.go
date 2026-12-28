package bootstrap

import (
	"context"
	"strings"
	"testing"
	"time"

	marketdatacontract "example.com/stock-analysis-flow/internal/marketdata/contract"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
)

type quantResearchDataBatchPortStub struct {
	request marketdatacontract.CrossSectionalResearchBatchCreateRequest
	purpose string
	refs    marketdatacontract.CrossSectionalResearchBatchSnapshotReferences
}

func (stub *quantResearchDataBatchPortStub) CreateCrossSectionalResearchSnapshot(context.Context, marketdatacontract.CrossSectionalResearchCreateRequest, string) (marketdatacontract.CrossSectionalResearchSnapshotReferences, error) {
	return marketdatacontract.CrossSectionalResearchSnapshotReferences{}, nil
}

func (stub *quantResearchDataBatchPortStub) ReadAuthorizedCrossSectionalResearchSnapshot(context.Context, string, string, string) (marketdatacontract.CrossSectionalResearchSnapshot, error) {
	return marketdatacontract.CrossSectionalResearchSnapshot{}, nil
}

func (stub *quantResearchDataBatchPortStub) CreateCrossSectionalResearchBatchSnapshot(_ context.Context, request marketdatacontract.CrossSectionalResearchBatchCreateRequest, purpose string) (marketdatacontract.CrossSectionalResearchBatchSnapshotReferences, error) {
	stub.request = request
	stub.purpose = purpose
	return stub.refs, nil
}

func (stub *quantResearchDataBatchPortStub) ReadAuthorizedCrossSectionalResearchBatchSnapshot(context.Context, string, string, string) (marketdatacontract.CrossSectionalResearchBatchSnapshot, error) {
	return marketdatacontract.CrossSectionalResearchBatchSnapshot{}, nil
}

var _ quantResearchDataSnapshotPort = (*quantResearchDataBatchPortStub)(nil)
var _ quantResearchDataSnapshotBatchPort = (*quantResearchDataBatchPortStub)(nil)

func TestQuantResearchDataSnapshotAdapterCreatesOneDataOwnedBatch(t *testing.T) {
	systemAsOf := time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC)
	firstAsOf := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	secondAsOf := time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)
	stub := &quantResearchDataBatchPortStub{
		refs: marketdatacontract.CrossSectionalResearchBatchSnapshotReferences{
			SnapshotRef:      "data_snapshot:sha256:" + strings.Repeat("a", 64),
			AuthorizationRef: "data_authorization:sha256:" + strings.Repeat("b", 64),
		},
	}
	adapter, err := newQuantResearchDataSnapshotAdapter(stub)
	if err != nil {
		t.Fatal(err)
	}
	request := quantcontract.ResearchDataSnapshotBatchRequest{Requests: []quantcontract.ResearchDataSnapshotRequest{
		{
			Universe:     quantcontract.ResearchUniverseSpec{Kind: quantcontract.ResearchUniverseExplicitSymbols, Symbols: []string{"600000.SH", "600036.SH"}},
			DecisionDate: "2026-12-22", DecisionAsOf: firstAsOf, ResearchSystemAsOf: systemAsOf,
			HistoryStartDate: "2026-12-01", ForwardReturnTradingDays: 1,
			FeatureAdjustmentBasis: "none", OutcomeAdjustmentBasis: "none",
			RequiredFields: []string{"close"}, AllowedProviderCodes: []string{"eastmoney"},
		},
		{
			Universe:     quantcontract.ResearchUniverseSpec{Kind: quantcontract.ResearchUniverseExplicitSymbols, Symbols: []string{"600000.SH", "600036.SH"}},
			DecisionDate: "2026-12-23", DecisionAsOf: secondAsOf, ResearchSystemAsOf: systemAsOf,
			HistoryStartDate: "2026-12-01", ForwardReturnTradingDays: 1,
			FeatureAdjustmentBasis: "none", OutcomeAdjustmentBasis: "none",
			RequiredFields: []string{"close"}, AllowedProviderCodes: []string{"eastmoney"},
		},
	}}
	got, err := adapter.CreateResearchDataSnapshotBatch(context.Background(), request)
	if err != nil {
		t.Fatalf("CreateResearchDataSnapshotBatch() error = %v", err)
	}
	if stub.purpose != quantcontract.ResearchDataPurposeCode ||
		stub.request.HistoryStartDate != "2026-12-01" ||
		stub.request.ResearchSystemAsOf != systemAsOf ||
		stub.request.FeatureAdjustmentBasis != "none" ||
		stub.request.OutcomeAdjustmentBasis != "none" ||
		len(stub.request.Symbols) != 2 || stub.request.Symbols[0] != "600000.SH" ||
		len(stub.request.Decisions) != 2 ||
		stub.request.Decisions[0].DecisionDate != "2026-12-22" ||
		!stub.request.Decisions[0].DecisionAsOf.Equal(firstAsOf) ||
		stub.request.Decisions[1].DecisionDate != "2026-12-23" ||
		!stub.request.Decisions[1].DecisionAsOf.Equal(secondAsOf) {
		t.Fatalf("Data batch request was not mapped from the complete Quant request: %+v purpose=%q", stub.request, stub.purpose)
	}
	if got.BatchSnapshotRef != stub.refs.SnapshotRef || got.AuthorizationRef != stub.refs.AuthorizationRef {
		t.Fatalf("Data parent references were not preserved: got=%+v want=%+v", got, stub.refs)
	}
}
