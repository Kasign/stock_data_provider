// Package bootstrap exposes Notification-owned persistence and receive-path assembly.
package bootstrap

import (
	"database/sql"
	"errors"
	"io/fs"

	"example.com/stock-analysis-flow/internal/notification/application"
	"example.com/stock-analysis-flow/internal/notification/schema"
	"example.com/stock-analysis-flow/internal/notification/storage"
	"example.com/stock-analysis-flow/internal/platform/eventcontract"
)

// NewEventReceiver assembles Notification's schema validation and transactional Inbox acceptance path.
// The Root retains ownership of the database, schema filesystem and process clock.
func NewEventReceiver(
	db *sql.DB,
	schemaFS fs.FS,
	limits schema.ResourceLimits,
	payloadSchemas []eventcontract.PayloadSchema,
	clock application.Clock,
) (*application.EventReceiver, error) {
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
	return application.NewEventReceiver(registry, inbox, clock)
}
