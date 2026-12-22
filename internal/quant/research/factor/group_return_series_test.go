package factor

import "testing"

func stringValue(value string) *string { return &value }

func TestAnalyzeGroupReturnSeriesUsesEqualDecisionDateWeight(t *testing.T) {
	observations := []DatedGroupReturnObservation{
		{
			DecisionDate: "2026-12-14",
			Groups: []GroupReturn{
				{Group: 1, SampleCount: 100, Return: stringValue("0.200000000000")},
				{Group: 2, SampleCount: 100, Return: stringValue("0.400000000000")},
			},
			TopBottomSpread: stringValue("0.200000000000"),
		},
		{
			DecisionDate: "2026-12-11",
			Groups: []GroupReturn{
				{Group: 1, SampleCount: 1, Return: stringValue("0.000000000000")},
				{Group: 2, SampleCount: 1, Return: stringValue("0.100000000000")},
			},
			TopBottomSpread: stringValue("0.100000000000"),
		},
	}
	got, err := AnalyzeGroupReturnSeries(observations)
	if err != nil {
		t.Fatal(err)
	}
	if got.DecisionCount != 2 || got.Groups[0].DecisionCount != 2 ||
		got.Groups[0].MeanReturn == nil || *got.Groups[0].MeanReturn != "0.100000000000" ||
		got.Groups[1].MeanReturn == nil || *got.Groups[1].MeanReturn != "0.250000000000" ||
		got.MeanTopBottomSpread == nil || *got.MeanTopBottomSpread != "0.150000000000" {
		t.Fatalf("unexpected equal-date aggregation: %+v", got)
	}
}

func TestAnalyzeGroupReturnSeriesRetainsInsufficientDates(t *testing.T) {
	observations := []DatedGroupReturnObservation{
		{
			DecisionDate: "2026-12-11",
			Groups:       []GroupReturn{{Group: 1}, {Group: 2}},
		},
		{
			DecisionDate: "2026-12-14",
			Groups: []GroupReturn{
				{Group: 1, SampleCount: 2, Return: stringValue("0.010000000000")},
				{Group: 2, SampleCount: 2, Return: stringValue("0.030000000000")},
			},
			TopBottomSpread: stringValue("0.020000000000"),
		},
	}
	got, err := AnalyzeGroupReturnSeries(observations)
	if err != nil {
		t.Fatal(err)
	}
	if got.DecisionCount != 2 || got.Groups[0].DecisionCount != 1 ||
		got.Groups[0].MeanReturn == nil || *got.Groups[0].MeanReturn != "0.010000000000" ||
		got.TopBottomSpreadDecisionCount != 1 {
		t.Fatalf("insufficient date was not retained correctly: %+v", got)
	}
}

func TestAnalyzeGroupReturnSeriesRejectsInvalidDateAndGroupSemantics(t *testing.T) {
	base := []DatedGroupReturnObservation{
		{DecisionDate: "2026-12-11", Groups: []GroupReturn{{Group: 1}, {Group: 2}}},
		{DecisionDate: "2026-12-14", Groups: []GroupReturn{{Group: 1}, {Group: 2}}},
	}
	cases := map[string]func([]DatedGroupReturnObservation){
		"duplicate date":                    func(v []DatedGroupReturnObservation) { v[1].DecisionDate = v[0].DecisionDate },
		"wrong group index":                 func(v []DatedGroupReturnObservation) { v[1].Groups[0].Group = 2 },
		"return on empty group":             func(v []DatedGroupReturnObservation) { v[1].Groups[0].Return = stringValue("0.01") },
		"missing return on populated group": func(v []DatedGroupReturnObservation) { v[1].Groups[0].SampleCount = 1 },
		"spread without endpoints":          func(v []DatedGroupReturnObservation) { v[1].TopBottomSpread = stringValue("0.01") },
		"spread does not match endpoints": func(v []DatedGroupReturnObservation) {
			v[1].Groups[0] = GroupReturn{Group: 1, SampleCount: 1, Return: stringValue("0.010000000000")}
			v[1].Groups[1] = GroupReturn{Group: 2, SampleCount: 1, Return: stringValue("0.030000000000")}
			v[1].TopBottomSpread = stringValue("0.030000000000")
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			candidate := append([]DatedGroupReturnObservation(nil), base...)
			candidate[0].Groups = append([]GroupReturn(nil), base[0].Groups...)
			candidate[1].Groups = append([]GroupReturn(nil), base[1].Groups...)
			mutate(candidate)
			if _, err := AnalyzeGroupReturnSeries(candidate); err == nil {
				t.Fatal("invalid group return series unexpectedly accepted")
			}
		})
	}
}
