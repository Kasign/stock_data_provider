package application

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/service"
)

// 这两个分类函数是"四个 Stage 一起失败"能否被定位的关键：
// 分类丢失，Quant 只能看到 execution_failed；分类正确，WebUI 直接显示输入缺口。

func TestClassifyDailyBarsReadErrorMarksPITAbsenceAsInputGap(t *testing.T) {
	// 现场错误形态：Service 哨兵 + 自洽性说明，被 Snapshot Creator wrap 一层。
	cause := fmt.Errorf("%w: %s", service.ErrDailyBarsAsOfNotFound,
		"stored bars do not contain a source-coherent normalized series")
	classified := classifyDailyBarsReadError(fmt.Errorf("read PIT daily bars for Snapshot: %w", cause))

	var input *app.CloseSeriesInputError
	if !errors.As(classified, &input) || input == nil {
		t.Fatalf("classified error %v did not carry CloseSeriesInputError", classified)
	}
	if input.Reason != app.CloseSeriesInputPITUnavailable {
		t.Fatalf("reason = %q, want %q", input.Reason, app.CloseSeriesInputPITUnavailable)
	}
	// 细节必须保留：日志要靠它区分"没数据"与"数据不自洽"。
	if !strings.Contains(input.Detail, "source-coherent") {
		t.Fatalf("detail lost the original cause: %q", input.Detail)
	}
}

func TestClassifyDailyBarsReadErrorLeavesStorageFailureUnclassified(t *testing.T) {
	original := errors.New("point-in-time revision storage query failed: connection refused")
	got := classifyDailyBarsReadError(original)
	if got != original {
		t.Fatalf("storage failure was rewritten to %v", got)
	}
	var input *app.CloseSeriesInputError
	if errors.As(got, &input) {
		t.Fatal("storage failure must not be classified as an input gap")
	}
	if classifyDailyBarsReadError(nil) != nil {
		t.Fatal("nil error must stay nil")
	}
}

func TestClassifyTradingStatusReadErrorMarksPITAbsenceAsInputGap(t *testing.T) {
	cause := fmt.Errorf("wrapped: %w", service.ErrSecurityTradingStatusAsOfNotFound)
	classified := classifyTradingStatusReadError(
		fmt.Errorf("read PIT trading status for Snapshot: %w", cause))

	var input *app.TradingFactsInputError
	if !errors.As(classified, &input) || input == nil {
		t.Fatalf("classified error %v did not carry TradingFactsInputError", classified)
	}
	if input.Reason != app.TradingFactsInputPITUnavailable {
		t.Fatalf("reason = %q, want %q", input.Reason, app.TradingFactsInputPITUnavailable)
	}
	if !strings.Contains(input.Detail, "security-trading-status") {
		t.Fatalf("detail lost the original cause: %q", input.Detail)
	}
}

func TestClassifyTradingStatusReadErrorLeavesStorageFailureUnclassified(t *testing.T) {
	original := errors.New("point-in-time storage query failed: i/o timeout")
	if got := classifyTradingStatusReadError(original); got != original {
		t.Fatalf("storage failure was rewritten to %v", got)
	}
	var input *app.TradingFactsInputError
	if errors.As(original, &input) {
		t.Fatal("storage failure must not be classified as an input gap")
	}
}
