package service

import (
	"testing"
	"time"
)

// 现场问题：hithink / tickflow / pytdx 均报 `invalid ... start date ""`，
// 因为调用方只传 limit、Service 把空起点原样透传给了要求显式日期的 Provider。

func TestDailyBarsWindowStartDerivesEnoughNaturalDays(t *testing.T) {
	cases := []struct {
		name  string
		end   string
		limit int
		want  string
	}{
		{"default 120 bars", "2026-12-05", 120, "2025-11-30"},
		{"tiny limit keeps a floor", "2026-12-05", 1, "2026-11-05"},
		{"large limit scales", "2026-12-05", 250, "2024-11-05"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got, err := dailyBarsWindowStart(testCase.end, testCase.limit)
			if err != nil {
				t.Fatalf("dailyBarsWindowStart() error = %v", err)
			}
			if got != testCase.want {
				t.Fatalf("start = %q, want %q", got, testCase.want)
			}
			// 派生窗口必须早于结束日，Provider 才不会再次收到空值或倒置区间。
			if got >= testCase.end {
				t.Fatalf("derived start %q is not before end %q", got, testCase.end)
			}
		})
	}
}

func TestDailyBarsWindowStartCoversRequestedTradingDays(t *testing.T) {
	// 250 个交易日约为一年；派生窗口必须不短于该自然日跨度。
	got, err := dailyBarsWindowStart("2026-12-05", 120)
	if err != nil {
		t.Fatalf("dailyBarsWindowStart() error = %v", err)
	}
	start, _ := time.Parse("2006-01-02", got)
	end, _ := time.Parse("2006-01-02", "2026-12-05")
	spanDays := int(end.Sub(start).Hours() / 24)
	if spanDays < 250 {
		t.Fatalf("derived window is only %d natural days, cannot cover 120 trading days", spanDays)
	}
}

func TestDailyBarsWindowStartRejectsInvalidEnd(t *testing.T) {
	for _, end := range []string{"", "2026-13-01", "2026-1-5", "not-a-date"} {
		if _, err := dailyBarsWindowStart(end, 120); err == nil {
			t.Fatalf("end %q must be rejected", end)
		}
	}
}
