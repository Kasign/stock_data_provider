package bootstrap

import (
	"database/sql"
	"testing"
	"testing/fstest"
	"time"

	"example.com/stock-analysis-flow/internal/notification/schema"
)

type testClock struct{}

func (testClock) Now() time.Time { return time.Now().UTC() }

func TestNewEventReceiverRequiresDatabase(t *testing.T) {
	if _, err := NewEventReceiver(nil, nil, schema.ResourceLimits{}, nil, nil); err == nil {
		t.Fatal("Notification EventReceiver accepted a nil database")
	}
}

func TestNewEventReceiverRequiresSchemaFilesystem(t *testing.T) {
	if _, err := NewEventReceiver(&sql.DB{}, nil, schema.ResourceLimits{}, nil, testClock{}); err == nil {
		t.Fatal("Notification EventReceiver accepted a nil schema filesystem")
	}
}

func TestNewEventReceiverRequiresClock(t *testing.T) {
	if _, err := NewEventReceiver(&sql.DB{}, fstest.MapFS{}, schema.ResourceLimits{}, nil, nil); err == nil {
		t.Fatal("Notification EventReceiver accepted a nil clock")
	}
}
