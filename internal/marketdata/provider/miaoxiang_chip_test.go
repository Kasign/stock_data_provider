package provider

import "testing"

func TestLatestMXObservationRowSelectsNewestDateRegardlessOfOrder(t *testing.T) {
	rows := []map[string]string{
		{"_date": "2026-12-24", "平均成本": "10"},
		{"_date": "2026-12-26", "平均成本": "12"},
		{"_date": "2026-12-25", "平均成本": "11"},
	}
	got := latestMXObservationRow(rows)
	if got["平均成本"] != "12" {
		t.Fatalf("expected latest dated row, got %+v", got)
	}
}

func TestLatestMXObservationRowFallsBackWhenDatesAreUnavailable(t *testing.T) {
	rows := []map[string]string{
		{"_date": "unknown", "平均成本": "10"},
		{"_date": "", "平均成本": "12"},
	}
	got := latestMXObservationRow(rows)
	if got["平均成本"] != "10" {
		t.Fatalf("expected first row fallback when no usable date exists, got %+v", got)
	}
}

func TestLatestMXObservationRowSkipsNewestRowWithInvalidAverageCost(t *testing.T) {
	rows := []map[string]string{
		{"_date": "2026-12-25", "平均成本": "10"},
		{"_date": "2026-12-26", "平均成本": "bad"},
	}
	got := latestMXObservationRow(rows)
	if got["平均成本"] != "10" || got["_date"] != "2026-12-25" {
		t.Fatalf("expected newest row with valid average cost, got %+v", got)
	}
}

func TestLatestMXObservationRowPrefersNewestValidAverageCost(t *testing.T) {
	rows := []map[string]string{
		{"_date": "2026-12-25", "平均成本": "10"},
		{"_date": "2026-12-26", "平均成本": "12"},
	}
	got := latestMXObservationRow(rows)
	if got["平均成本"] != "12" {
		t.Fatalf("expected newest valid row, got %+v", got)
	}
}

func TestLatestMXObservationRowWithoutDatesPrefersValidAverageCost(t *testing.T) {
	rows := []map[string]string{
		{"_date": "unknown", "平均成本": ""},
		{"_date": "", "平均成本": "12"},
	}
	got := latestMXObservationRow(rows)
	if got["平均成本"] != "12" {
		t.Fatalf("expected valid average-cost row, got %+v", got)
	}
}


func TestLatestMXObservationRowPrefersValidUndatedRowWhenDatedRowsAreInvalid(t *testing.T) {
	rows := []map[string]string{
		{"_date": "2026-12-26", "平均成本": "bad"},
		{"_date": "", "平均成本": "12"},
	}
	got := latestMXObservationRow(rows)
	if got["平均成本"] != "12" {
		t.Fatalf("expected valid undated row over invalid dated row, got %+v", got)
	}
}

func TestLatestMXObservationRowWithoutDatesAndValidAverageCostFallsBackToFirst(t *testing.T) {
	rows := []map[string]string{
		{"_date": "unknown", "平均成本": ""},
		{"_date": "", "平均成本": "bad"},
	}
	got := latestMXObservationRow(rows)
	if got["_date"] != rows[0]["_date"] || got["平均成本"] != rows[0]["平均成本"] {
		t.Fatalf("expected first-row fallback, got %+v", got)
	}
}
