package factor

import "testing"

func TestAnalyzeGroupReturnsKeepsTiesTogetherAndUsesEqualWeight(t *testing.T) {
	result, err := AnalyzeGroupReturns([]GroupObservation{
		{Symbol: "A", FactorValue: "1", ForwardReturn: "0.01"},
		{Symbol: "B", FactorValue: "1", ForwardReturn: "0.03"},
		{Symbol: "C", FactorValue: "2", ForwardReturn: "0.05"},
		{Symbol: "D", FactorValue: "3", ForwardReturn: "0.07"},
		{Symbol: "E", FactorValue: "4", ForwardReturn: "0.09"},
		{Symbol: "F", FactorValue: "5", ForwardReturn: "0.11"},
	}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if result.Groups[0].SampleCount != 2 || result.Groups[0].Return == nil || *result.Groups[0].Return != "0.020000000000" {
		t.Fatalf("unexpected first group: %+v", result.Groups[0])
	}
	if result.TopBottomSpread == nil || *result.TopBottomSpread != "0.080000000000" {
		t.Fatalf("unexpected spread: %+v", result.TopBottomSpread)
	}
}

func TestAnalyzeGroupReturnsLeavesGroupsEmptyWhenFactorValuesAreTied(t *testing.T) {
	result, err := AnalyzeGroupReturns([]GroupObservation{
		{Symbol: "A", FactorValue: "1", ForwardReturn: "-0.1"},
		{Symbol: "B", FactorValue: "1", ForwardReturn: "0"},
		{Symbol: "C", FactorValue: "1", ForwardReturn: "0.1"},
		{Symbol: "D", FactorValue: "1", ForwardReturn: "0.2"},
	}, 4)
	if err != nil {
		t.Fatal(err)
	}
	nonEmpty := 0
	for _, group := range result.Groups {
		if group.SampleCount > 0 {
			nonEmpty++
			if group.Return == nil {
				t.Fatalf("non-empty group must have a return: %+v", group)
			}
		} else if group.Return != nil {
			t.Fatalf("empty group must have null return: %+v", group)
		}
	}
	if nonEmpty != 1 || result.TopBottomSpread != nil {
		t.Fatalf("tied factor values must stay in one group: %+v", result)
	}
}

func TestAnalyzeGroupReturnsRejectsInvalidAndDuplicateInput(t *testing.T) {
	observations := []GroupObservation{
		{Symbol: "A", FactorValue: "1", ForwardReturn: "0.1"},
		{Symbol: "A", FactorValue: "2", ForwardReturn: "0.2"},
	}
	if _, err := AnalyzeGroupReturns(observations, 2); err == nil {
		t.Fatal("expected duplicate symbol rejection")
	}
	if _, err := AnalyzeGroupReturns(observations[:1], 1); err == nil {
		t.Fatal("expected invalid group count rejection")
	}
	if _, err := AnalyzeGroupReturns([]GroupObservation{
		{Symbol: "A", FactorValue: "1", ForwardReturn: "-1"},
		{Symbol: "B", FactorValue: "2", ForwardReturn: "0"},
	}, 2); err == nil {
		t.Fatal("expected total-loss boundary rejection")
	}
}

func TestAnalyzeICSeriesSummary(t *testing.T) {
	result, err := AnalyzeICSeries([]ICObservation{
		{DecisionDate: "2026-12-03", RankIC: 0.2},
		{DecisionDate: "2026-12-01", RankIC: 0.4},
		{DecisionDate: "2026-12-02", RankIC: -0.1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.SampleCount != 3 || result.FirstDecisionDate != "2026-12-01" || result.LastDecisionDate != "2026-12-03" {
		t.Fatalf("unexpected summary: %+v", result)
	}
	if result.ICIR == nil || result.PositiveRatio < 0.66 || result.PositiveRatio > 0.67 {
		t.Fatalf("unexpected stability metrics: %+v", result)
	}
}

func TestAnalyzeICSeriesRejectsDuplicateAndUndefinedICIR(t *testing.T) {
	if _, err := AnalyzeICSeries([]ICObservation{
		{DecisionDate: "2026-12-01", RankIC: 0.1},
		{DecisionDate: "2026-12-01", RankIC: 0.2},
	}); err == nil {
		t.Fatal("expected duplicate date rejection")
	}
	result, err := AnalyzeICSeries([]ICObservation{
		{DecisionDate: "2026-12-01", RankIC: 0.2},
		{DecisionDate: "2026-12-02", RankIC: 0.2},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.ICIR != nil {
		t.Fatalf("constant IC series must have undefined ICIR: %+v", result)
	}
}
