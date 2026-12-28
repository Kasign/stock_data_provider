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
