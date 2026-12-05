package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/provider"
)

// 现场问题：调用方只传 limit 时，Service 把空 start 原样交给 Provider，
// hithink/tickflow/pytdx 直接以 `invalid ... start date ""` 失败。

type recordingStartBarProvider struct {
	fakeProvider
	seenStart string
}

func (p *recordingStartBarProvider) FetchDailyBars(
	ctx context.Context, symbol, start, end string, limit int, basis model.AdjustmentBasis,
) ([]model.DailyBar, error) {
	p.seenStart = start
	// 记录到起点即返回错误：既验证了参数，又避免写入需要真实 Store 的落库路径。
	return nil, errors.New("stop after capturing provider start")
}

func TestDailyBarsDerivesProviderStartWhenCallerOmitsIt(t *testing.T) {
	recorder := &recordingStartBarProvider{fakeProvider: fakeProvider{name: "recorder"}}
	svc := NewWithCapabilities(
		[]provider.NamedProvider{recorder}, nil, []provider.DailyBarProvider{recorder},
		nil, nil, 0, 0, 120, 2000,
		ResilienceConfig{Retries: 0, CircuitFailureThreshold: 2, CircuitCooldown: time.Minute},
		nil,
	)
	end := "2026-12-05"
	if _, _, _, err := svc.DailyBars(context.Background(), "600519.SH", "", end, 120, model.AdjustmentNone); err == nil {
		t.Fatal("all providers failed; an error is expected")
	}
	if recorder.seenStart == "" {
		t.Fatal("provider received an empty start date")
	}
	if recorder.seenStart >= end {
		t.Fatalf("derived provider start %q is not before end %q", recorder.seenStart, end)
	}
}

func TestDailyBarsKeepsExplicitStartForProvider(t *testing.T) {
	recorder := &recordingStartBarProvider{fakeProvider: fakeProvider{name: "recorder"}}
	svc := NewWithCapabilities(
		[]provider.NamedProvider{recorder}, nil, []provider.DailyBarProvider{recorder},
		nil, nil, 0, 0, 120, 2000,
		ResilienceConfig{Retries: 0, CircuitFailureThreshold: 2, CircuitCooldown: time.Minute},
		nil,
	)
	if _, _, _, err := svc.DailyBars(context.Background(), "600519.SH", "2026-10-01", "2026-12-05", 120, model.AdjustmentNone); err == nil {
		t.Fatal("all providers failed; an error is expected")
	}
	if recorder.seenStart != "2026-10-01" {
		t.Fatalf("explicit start = %q, want unchanged 2026-10-01", recorder.seenStart)
	}
}
