package application

import (
	"context"
	"errors"
	"testing"
	"time"
)

type historyIdentityStub struct {
	caller string
	err    error
}

func (s historyIdentityStub) AuthenticatedCallerRef(context.Context) (string, error) {
	return s.caller, s.err
}
func (historyIdentityStub) OriginatingRequestID(context.Context) *string { return nil }
func (historyIdentityStub) CorrelationID(context.Context) string         { return "" }

type historyReaderStub struct {
	caller string
	before *RunHistoryCursor
	limit  int
	items  []RunHistoryItem
	err    error
}

func (s *historyReaderStub) ListRuns(_ context.Context, caller string, before *RunHistoryCursor, limit int) ([]RunHistoryItem, error) {
	s.caller, s.before, s.limit = caller, before, limit
	return s.items, s.err
}

func TestListRunsUsesAuthenticatedCallerAndReturnsNextCursor(t *testing.T) {
	now := time.Date(2026, 12, 22, 1, 2, 3, 0, time.UTC)
	reader := &historyReaderStub{items: []RunHistoryItem{
		{RunRef: "run-3", Status: RunStatusFailed, TemplateRef: "quant.research", TemplateVersion: "1.0.0", SystemAsOf: now, CreatedAt: now},
		{RunRef: "run-2", Status: RunStatusRunning, TemplateRef: "quant.research", TemplateVersion: "1.0.0", SystemAsOf: now, CreatedAt: now.Add(-time.Minute)},
		{RunRef: "run-1", Status: RunStatusSucceeded, TemplateRef: "quant.research", TemplateVersion: "1.0.0", SystemAsOf: now, CreatedAt: now.Add(-2 * time.Minute)},
	}}
	service, err := NewListRunsService(historyIdentityStub{caller: "owner"}, reader)
	if err != nil {
		t.Fatal(err)
	}
	page, err := service.ListRuns(context.Background(), 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if reader.caller != "owner" || reader.limit != 3 || len(page.Items) != 2 || page.NextCursor == nil {
		t.Fatalf("unexpected history query: caller=%q limit=%d page=%#v", reader.caller, reader.limit, page)
	}
	if page.NextCursor.RunRef != "run-2" || !page.NextCursor.CreatedAt.Equal(now.Add(-time.Minute)) {
		t.Fatalf("next cursor = %#v, want last returned item", page.NextCursor)
	}
	if page.Items[0].Status != RunStatusFailed || page.Items[1].Status != RunStatusRunning {
		t.Fatalf("history statuses were filtered or reordered: %#v", page.Items)
	}
}

func TestListRunsRejectsUnauthenticatedCallerBeforeStorage(t *testing.T) {
	reader := &historyReaderStub{}
	service, err := NewListRunsService(historyIdentityStub{err: errors.New("session unavailable")}, reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.ListRuns(context.Background(), 20, nil); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("ListRuns error = %v, want ErrUnauthenticated", err)
	}
	if reader.caller != "" {
		t.Fatal("unauthenticated request reached history storage")
	}
}

func TestListRunsRejectsInvalidPageSizeAndCursor(t *testing.T) {
	reader := &historyReaderStub{}
	service, err := NewListRunsService(historyIdentityStub{caller: "owner"}, reader)
	if err != nil {
		t.Fatal(err)
	}
	for _, limit := range []int{0, 51} {
		if _, err := service.ListRuns(context.Background(), limit, nil); !errors.Is(err, ErrInvalidCommand) {
			t.Fatalf("ListRuns limit %d error = %v", limit, err)
		}
	}
	cursor := &RunHistoryCursor{RunRef: "run-1"}
	if _, err := service.ListRuns(context.Background(), 20, cursor); !errors.Is(err, ErrInvalidCommand) {
		t.Fatalf("ListRuns invalid cursor error = %v", err)
	}
	if reader.caller != "" {
		t.Fatal("invalid pagination input reached history storage")
	}
}

func TestListRunsPropagatesStorageFailure(t *testing.T) {
	want := errors.New("database unavailable")
	service, err := NewListRunsService(historyIdentityStub{caller: "owner"}, &historyReaderStub{err: want})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.ListRuns(context.Background(), 20, nil); !errors.Is(err, want) {
		t.Fatalf("ListRuns error = %v, want wrapped storage error", err)
	}
}
