package application

import (
	"context"
	"testing"
)

type unknownDeliveryScannerFake struct {
	ids   []string
	limit int
	after string
	err   error
}

func (f *unknownDeliveryScannerFake) ListUnknownDeliveryIDs(
	_ context.Context, after string, limit int,
) ([]string, error) {
	f.after, f.limit = after, limit
	return append([]string(nil), f.ids...), f.err
}

func TestUnknownDeliveryReconciliationPageIsBoundedAndAdvancesCursor(t *testing.T) {
	service, _, repository, now := unknownReconciliationServiceFixture(t, "accepted", true)
	deliveryID := serviceDeliveryID(service)
	scanner := &unknownDeliveryScannerFake{ids: []string{deliveryID}}
	calls := 0

	report, err := service.ReconcilePage(
		context.Background(), scanner, "", now, 20,
		func() (float64, error) { calls++; return 0.5, nil },
	)
	if err != nil {
		t.Fatalf("reconcile page: %v", err)
	}
	if scanner.limit != 20 || scanner.after != "" || report.Scanned != 1 ||
		report.Reconciled != 1 || report.Failed != 0 ||
		report.NextCursor != "" || !report.PageComplete ||
		calls != 1 || repository.calls != 1 {
		t.Fatalf("unexpected bounded page result: report=%+v scan=%+v entropy=%d writes=%d",
			report, scanner, calls, repository.calls)
	}
}

func TestUnknownDeliveryReconciliationPageRejectsInvalidScannerOrder(t *testing.T) {
	service, _, _, now := unknownReconciliationServiceFixture(t, "accepted", true)
	scanner := &unknownDeliveryScannerFake{ids: []string{"delivery-z", "delivery-a"}}
	if _, err := service.ReconcilePage(
		context.Background(), scanner, "", now, 10,
		func() (float64, error) { return 0.5, nil },
	); err == nil {
		t.Fatal("scanner results must be strictly ordered")
	}
}

func TestUnknownDeliveryReconciliationPageRejectsScannerOverLimit(t *testing.T) {
	service, _, _, now := unknownReconciliationServiceFixture(t, "accepted", true)
	scanner := &unknownDeliveryScannerFake{ids: []string{"delivery-a", "delivery-b"}}
	if _, err := service.ReconcilePage(
		context.Background(), scanner, "", now, 1,
		func() (float64, error) { return 0.5, nil },
	); err == nil {
		t.Fatal("scanner must not exceed the requested limit")
	}
}

func TestUnknownDeliveryReconciliationEmptyTailPageClearsCursor(t *testing.T) {
	service, _, _, now := unknownReconciliationServiceFixture(t, "accepted", true)
	scanner := &unknownDeliveryScannerFake{}
	report, err := service.ReconcilePage(
		context.Background(), scanner, "delivery-last", now, 20,
		func() (float64, error) { return 0.5, nil },
	)
	if err != nil {
		t.Fatalf("reconcile empty tail page: %v", err)
	}
	if !report.PageComplete || report.Scanned != 0 || report.NextCursor != "" {
		t.Fatalf("empty completion page must clear continuation cursor: %+v", report)
	}
}
