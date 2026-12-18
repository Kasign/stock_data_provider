package service

import (
	"errors"
	"testing"

	"example.com/stock-analysis-flow/internal/marketdata/app"
)

// Service 的公开哨兵必须是 app 哨兵的别名，而不是各自 new 一份：
// Application 层只依赖 app 包做输入缺口分类，两者一旦分裂，
// errors.Is 会静默失效，四个 Stage 又会退回 execution_failed。
func TestPITAbsenceSentinelsShareTheAppAuthority(t *testing.T) {
	if !errors.Is(ErrDailyBarsAsOfNotFound, app.ErrDailyBarsPITNotFound) {
		t.Fatal("service ErrDailyBarsAsOfNotFound is not the app sentinel")
	}
	if !errors.Is(app.ErrDailyBarsPITNotFound, ErrDailyBarsAsOfNotFound) {
		t.Fatal("app ErrDailyBarsPITNotFound is not the service sentinel")
	}
	if !errors.Is(ErrSecurityTradingStatusAsOfNotFound, app.ErrTradingStatusPITNotFound) {
		t.Fatal("service ErrSecurityTradingStatusAsOfNotFound is not the app sentinel")
	}
	if !errors.Is(app.ErrTradingStatusPITNotFound, ErrSecurityTradingStatusAsOfNotFound) {
		t.Fatal("app ErrTradingStatusPITNotFound is not the service sentinel")
	}
}
