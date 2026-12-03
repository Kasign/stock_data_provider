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

var ErrClockUnavailable = errors.New("Notification clock is unavailable")

// Clock is the minimal time source required by Notification's receive path.
type Clock interface {
	Now() time.Time
}

// EventReceiver is the minimal receive capability exposed to Root Server.
type EventReceiver interface {
	Receive(context.Context, []byte) error
}

type eventReceiver struct {
	next interface {
		Receive(context.Context, []byte) (application.ReceiveEventResult, error)
	}
}

func (r eventReceiver) Receive(ctx context.Context, raw []byte) error {
	if r.next == nil {
		return errors.New("Notification EventReceiver is unavailable")
	}
	_, err := r.next.Receive(ctx, raw)
	return err
}

// NewEventReceiver assembles Notification's schema validation and transactional Inbox acceptance path.
// The Root retains ownership of the database, schema filesystem and process clock.
func NewEventReceiver(
	db *sql.DB,
	schemaFS fs.FS,
	limits schema.ResourceLimits,
	payloadSchemas []eventcontract.PayloadSchema,
	clock Clock,
) (EventReceiver, error) {
	if db == nil {
		return nil, errors.New("Notification EventReceiver requires the shared SQL database")
	}
	if schemaFS == nil {
		return nil, errors.New("Notification EventReceiver requires the event schema filesystem")
	}
	if clock == nil {
		return nil, ErrClockUnavailable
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
