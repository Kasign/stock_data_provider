package bootstrap

import (
	"database/sql"
	"testing"

	researchflowapplication "example.com/stock-analysis-flow/internal/researchflow/application"
	researchflowstorage "example.com/stock-analysis-flow/internal/researchflow/storage"
)

// newResearchflowStageOutputResourceReaderForTest creates a test-only storage reader.
// Raw immutable resource inspection belongs to persistence integration assertions;
// it must not be added back to the authenticated OwnerStore contract.
func newResearchflowStageOutputResourceReaderForTest(
	t *testing.T,
	db *sql.DB,
) researchflowapplication.StageOutputResourceReader {
	t.Helper()
	reader, err := researchflowstorage.NewMySQLRunRepository(db, researchflowstorage.CapacityLimits{
		MaxQueuedRuns: 10,
		MaxWorkers:    1,
	})
	if err != nil {
		t.Fatalf("create Researchflow Stage Output test reader: %v", err)
	}
	return reader
}

var _ researchflowapplication.StageOutputResourceReader = (*researchflowstorage.MySQLRunRepository)(nil)
