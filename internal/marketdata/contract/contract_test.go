package contract

import (
	"errors"
	"fmt"
	"testing"

	marketdataapplication "example.com/stock-analysis-flow/internal/marketdata/application"
	marketdataauthorization "example.com/stock-analysis-flow/internal/marketdata/authorization"
)

func TestAliasesMatchAuthority(t *testing.T) {
	if DailyBarsV2PolicyRef != marketdataauthorization.DailyBarsV2PolicyRef ||
		SecurityStatusFactsPolicyRef != marketdataauthorization.SecurityStatusFactsPolicyRef ||
		OrderBookFactsPolicyRef != marketdataauthorization.OrderBookFactsPolicyRef {
		t.Fatal("policy refs drifted from authority")
	}
	if !errors.Is(ErrPolicyInvalid, marketdataauthorization.ErrPolicyInvalid) ||
		!errors.Is(ErrDataPolicyOwnerUnavailable, marketdataapplication.ErrDataPolicyOwnerUnavailable) {
		t.Fatal("error aliases drifted from authority")
	}
}

func TestClassifyDataPolicyErrorMatchesOriginalSentinelMapping(t *testing.T) {
	// 原 HTTP 映射：NotPublished / Conflict / Invalid(含 ErrPolicyInvalid) / OwnerDenied / Unavailable
	tests := []struct {
		err  error
		want DataPolicyErrorKind
	}{
		{fmt.Errorf("x: %w", marketdataapplication.ErrDataPolicyNotPublished), DataPolicyErrorNotPublished},
		{fmt.Errorf("x: %w", marketdataapplication.ErrDataPolicyVersionConflict), DataPolicyErrorConflict},
		{fmt.Errorf("x: %w", marketdataapplication.ErrDataPolicyInvalidChange), DataPolicyErrorInvalid},
		{fmt.Errorf("x: %w", marketdataauthorization.ErrPolicyInvalid), DataPolicyErrorInvalid},
		{fmt.Errorf("x: %w", marketdataapplication.ErrDataPolicyOwnerDenied), DataPolicyErrorOwnerDenied},
		{fmt.Errorf("x: %w", marketdataapplication.ErrDataPolicyOwnerUnavailable), DataPolicyErrorUnavailable},
		{errors.New("boom"), DataPolicyErrorNone},
		{nil, DataPolicyErrorNone},
		// 多哨兵错误必须按原 HTTP switch 顺序（NotPublished→Conflict→Invalid→...）分类，
		// 否则会把原本 409 的响应错投影成 400。
		{errors.Join(marketdataapplication.ErrDataPolicyVersionConflict,
			marketdataapplication.ErrDataPolicyInvalidChange), DataPolicyErrorConflict},
		{errors.Join(marketdataapplication.ErrDataPolicyNotPublished,
			marketdataapplication.ErrDataPolicyVersionConflict), DataPolicyErrorNotPublished},
	}
	for _, tt := range tests {
		if got := ClassifyDataPolicyError(tt.err); got != tt.want {
			t.Fatalf("ClassifyDataPolicyError(%v) = %q, want %q", tt.err, got, tt.want)
		}
	}
}
