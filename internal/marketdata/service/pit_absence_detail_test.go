package service

import (
	"strings"
	"testing"

	"example.com/stock-analysis-flow/internal/marketdata/model"
)

// 现场问题：所有 PIT 日线缺口都退化成同一句
// "stored bars do not contain a source-coherent normalized series"，
// 无法区分「根本没落库」「只有别的复权口径」「元数据不合格」「来源不一致」。

func TestPITDailyBarsAbsenceMessageNoRevision(t *testing.T) {
	message := pitDailyBarsAbsenceMessage("2026-01-01", "2026-12-05", model.AdjustmentNone, 0, 0, "", nil)
	if !strings.Contains(message, "no daily-bar revision was stored") {
		t.Fatalf("message = %q, want explicit absence wording", message)
	}
	if !strings.Contains(message, "adjustment_basis=none") {
		t.Fatalf("message = %q, must name the requested basis", message)
	}
}

func TestPITDailyBarsAbsenceMessageNamesConflictingBasis(t *testing.T) {
	message := pitDailyBarsAbsenceMessage("2026-01-01", "2026-12-05", model.AdjustmentNone, 0, 0, "", []string{"forward_adjusted"})
	if !strings.Contains(message, "stored revisions exist only for adjustment_basis=forward_adjusted") {
		t.Fatalf("message = %q, must expose the basis mismatch", message)
	}
}

func TestPITDailyBarsAbsenceMessageDistinguishesFilteredRevisions(t *testing.T) {
	message := pitDailyBarsAbsenceMessage("2026-01-01", "2026-12-05", model.AdjustmentNone, 42, 0, "", nil)
	if !strings.Contains(message, "42 daily-bar revision(s) stored") ||
		!strings.Contains(message, "none passed PIT metadata checks") {
		t.Fatalf("message = %q, want filtered-revision wording", message)
	}
}

func TestPITDailyBarsAbsenceMessageKeepsCoherenceDetail(t *testing.T) {
	message := pitDailyBarsAbsenceMessage(
		"2026-01-01", "2026-12-05",
		model.AdjustmentNone, 40, 30,
		"stored bars do not contain a source-coherent normalized series", nil,
	)
	if !strings.Contains(message, "40 revision(s), 30 candidate(s)") ||
		!strings.Contains(message, "source-coherent") {
		t.Fatalf("message = %q, want counts plus coherence detail", message)
	}
}
