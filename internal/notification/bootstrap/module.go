// Package bootstrap exposes Notification-owned startup contracts to the Root Server.
package bootstrap

import (
	"example.com/stock-analysis-flow/internal/notification/storage"
	platformstorage "example.com/stock-analysis-flow/internal/platform/storage"
)

const MigrationNamespace = storage.MigrationNamespace

// MigrationDefinitions returns the complete Notification schema changes owned by Notification.
func MigrationDefinitions() []platformstorage.Migration {
	return storage.Migrations()
}
