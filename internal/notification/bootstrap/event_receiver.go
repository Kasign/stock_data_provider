// Package bootstrap exposes Notification-owned persistence and receive-path assembly.
package bootstrap

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"time"

	"example.com/stock-analysis-flow/internal/notification/application"
	"example.com/stock-analysis-flow/internal/notification/schema"
	"example.com/stock-analysis-flow/internal/notification/storage"
	"example.com/stock-analysis-flow/internal/platform/eventcontract"
)

// ReceiveResult is the stable Notification-owned result of accepting an event.
type ReceiveResult struct {
	EventID    string
	AcceptedAt time.Time
	Duplicate  bool
}

// EventReceiver is the minimal receive capability exposed to Root Server.
type EventReceiver interface {
	Receive(context.Context, []byte) (ReceiveResult, error)
}

type eventReceiver struct {
	next interface {
		Receive(context.Context, []byte) (application.ReceiveEventResult, error)
	}
}

func (r eventReceiver) Receive(ctx context.Context, raw []byte) (ReceiveResult, error) {
	if r.next == nil {
		return ReceiveResult{}, errors.New("Notification EventReceiver is unavailable")
	}
	result, err := r.next.Receive(ctx, raw)
	if err != nil {
		return ReceiveResult{}, err
	}
	return ReceiveResult{EventID: result.EventID, AcceptedAt: result.AcceptedAt, Duplicate: result.Duplicate}, nil
}

// NewEventReceiver assembles Notification's schema validation and transactional Inbox acceptance path.
// The Root retains ownership of the database, schema filesystem and process clock.
func NewEventReceiver(
	db *sql.DB,
	schemaFS fs.FS,
	limits schema.ResourceLimits,
	payloadSchemas []eventcontract.PayloadSchema,
	clock application.Clock,
) (EventReceiver, error) {
	if db == nil {
		return nil, errors.New("Notification EventReceiver requires the shared SQL database")
	}
	if schemaFS == nil {
		return nil, errors.New("Notification EventReceiver requires the event schema filesystem")
	}
	if clock == nil {
		return nil, application.ErrClockUnavailable
	}
	fanoutWriter, err := storage.NewMySQLFanoutWorkItemRepository(db)
	if err != nil {
		return nil, err
	}
	inbox, err := storage.NewMySQLInboxRepository(db, fanoutWriter)
	if err != nil {
		return nil, err
	}
	registry, err := schema.NewRegistry(schemaFS, limits, payloadSchemas)
	if err != nil {
		return nil, err
	}
	receiver, err := application.NewEventReceiver(registry, inbox, clock)
	if err != nil {
		return nil, err
	}
	return eventReceiver{next: receiver}, nil
}
