package repository

import (
	"context"
	"strings"
	"testing"

	"example.com/stock-analysis-flow/internal/marketdata/app"
)

func TestCrossSectionalResearchBatchSnapshotStorageDisabledFailsClosed(t *testing.T) {
	ref := "data_snapshot:sha256:" + strings.Repeat("0", 64)
	if err := (*Store)(nil).SaveCrossSectionalResearchBatchSnapshot(context.Background(), app.CrossSectionalResearchBatchSnapshot{}); err == nil {
		t.Fatal("SaveCrossSectionalResearchBatchSnapshot() succeeded without storage")
	}
	if _, err := (*Store)(nil).GetCrossSectionalResearchBatchSnapshot(context.Background(), ref); err == nil {
		t.Fatal("GetCrossSectionalResearchBatchSnapshot() succeeded without storage")
	}
	if err := (&Store{}).SaveCrossSectionalResearchBatchSnapshot(context.Background(), app.CrossSectionalResearchBatchSnapshot{}); err == nil {
		t.Fatal("SaveCrossSectionalResearchBatchSnapshot() succeeded with an unconfigured Store")
	}
	if _, err := (&Store{}).GetCrossSectionalResearchBatchSnapshot(context.Background(), ref); err == nil {
		t.Fatal("GetCrossSectionalResearchBatchSnapshot() succeeded with an unconfigured Store")
	}
}
