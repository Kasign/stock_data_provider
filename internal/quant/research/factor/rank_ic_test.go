package factor

import (
	"errors"
	"math"
	"testing"
	"time"
)

func validRequest() Request {
	asOf := time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)
	return Request{
		DecisionDate: "2026-12-11", DecisionAsOf: asOf,
		ResearchSystemAsOf:     time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC),
		ForwardReturnStartDate: "2026-12-14", ForwardReturnEndDate: "2026-12-18",
		Observations: []Observation{
			{Symbol: "000001.SZ", FactorValue: "1.0000000000001", ForwardReturn: "0.01"},
			{Symbol: "000002.SZ", FactorValue: "2", ForwardReturn: "0.02"},
			{Symbol: "600000.SH", FactorValue: "3", ForwardReturn: "0.03"},
			{Symbol: "600001.SH", FactorValue: "4", ForwardReturn: "0.04"},
		},
	}
}

func TestAnalyzeRankICPerfectPositiveAndNegative(t *testing.T) {
	request := validRequest()
	result, err := AnalyzeRankIC(request)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(result.RankIC-1) > 1e-12 || result.SampleCount != 4 {
		t.Fatalf("unexpected positive RankIC: %+v", result)
	}
	for index := range request.Observations {
		request.Observations[index].ForwardReturn = []string{"0.04", "0.03", "0.02", "0.01"}[index]
	}
	result, err = AnalyzeRankIC(request)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(result.RankIC+1) > 1e-12 {
		t.Fatalf("unexpected negative RankIC: %+v", result)
	}
}

func TestAnalyzeRankICPreservesHighPrecisionFactorOrdering(t *testing.T) {
	request := validRequest()
	request.Observations[0].FactorValue = "1.0000000000000001"
	request.Observations[1].FactorValue = "1.0000000000000002"
	request.Observations[2].FactorValue = "1.0000000000000003"
	request.Observations[3].FactorValue = "1.0000000000000004"
	result, err := AnalyzeRankIC(request)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(result.RankIC-1) > 1e-12 {
		t.Fatalf("high-precision decimal ordering was lost: %+v", result)
	}
}

func TestAnalyzeRankICUsesAverageRanksForTies(t *testing.T) {
	request := validRequest()
	request.Observations[1].FactorValue = request.Observations[0].FactorValue
	result, err := AnalyzeRankIC(request)
	if err != nil {
		t.Fatal(err)
	}
	if result.RankIC <= 0 || result.RankIC >= 1 {
		t.Fatalf("expected a positive non-perfect correlation with ties, got %v", result.RankIC)
	}
}

func TestAnalyzeRankICRejectsFutureFeatureAndOutcomeDates(t *testing.T) {
	request := validRequest()
	request.ForwardReturnStartDate = request.DecisionDate
	if _, err := AnalyzeRankIC(request); !errors.Is(err, ErrInvalidCrossSection) {
		t.Fatalf("forward return must start after decision date: %v", err)
	}

	request = validRequest()
	request.ResearchSystemAsOf = time.Date(2026, 12, 17, 15, 59, 59, 0, time.UTC)
	if _, err := AnalyzeRankIC(request); !errors.Is(err, ErrInvalidCrossSection) {
		t.Fatalf("outcome end date after the research system date must fail: %v", err)
	}
}

func TestAnalyzeRankICRequiresDecisionAsOfOnDecisionDateInShanghai(t *testing.T) {
	request := validRequest()
	request.DecisionAsOf = time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	if _, err := AnalyzeRankIC(request); !errors.Is(err, ErrInvalidCrossSection) {
		t.Fatalf("expected DecisionAsOf outside Beijing trading date rejection, got %v", err)
	}
}

func TestAnalyzeRankICRejectsDuplicateAndInsufficientObservations(t *testing.T) {
	request := validRequest()
	request.Observations[1].Symbol = request.Observations[0].Symbol
	if _, err := AnalyzeRankIC(request); !errors.Is(err, ErrInvalidCrossSection) {
		t.Fatalf("expected duplicate symbol rejection, got %v", err)
	}

	request = validRequest()
	request.Observations = request.Observations[:2]
	if _, err := AnalyzeRankIC(request); !errors.Is(err, ErrInvalidCrossSection) {
		t.Fatalf("expected insufficient sample rejection, got %v", err)
	}
}

func TestAnalyzeRankICRejectsConstantAndMalformedValues(t *testing.T) {
	request := validRequest()
	for index := range request.Observations {
		request.Observations[index].FactorValue = "1"
	}
	if _, err := AnalyzeRankIC(request); !errors.Is(err, ErrInvalidCrossSection) {
		t.Fatalf("expected constant factor rejection, got %v", err)
	}

	request = validRequest()
	request.Observations[0].ForwardReturn = "NaN"
	if _, err := AnalyzeRankIC(request); !errors.Is(err, ErrInvalidCrossSection) {
		t.Fatalf("expected malformed decimal rejection, got %v", err)
	}
}

func TestAnalyzeRankICExposesUndefinedSentinelForConstantSeries(t *testing.T) {
	request := validRequest()
	for index := range request.Observations {
		request.Observations[index].FactorValue = "1"
	}
	_, err := AnalyzeRankIC(request)
	if !errors.Is(err, ErrInvalidCrossSection) {
		t.Fatalf("expected invalid cross-section compatibility, got %v", err)
	}
	if !errors.Is(err, ErrUndefinedRankIC) {
		t.Fatalf("expected undefined Rank IC sentinel, got %v", err)
	}
}

func TestAnalyzeRankICAcceptsEquivalentZeroOffsetLocations(t *testing.T) {
	request := validRequest()
	zeroOffset := time.FixedZone("UTC+0", 0)
	request.DecisionAsOf = request.DecisionAsOf.In(zeroOffset)
	request.ResearchSystemAsOf = request.ResearchSystemAsOf.In(zeroOffset)
	if _, err := AnalyzeRankIC(request); err != nil {
		t.Fatalf("equivalent zero-offset instants must be accepted: %v", err)
	}
}
