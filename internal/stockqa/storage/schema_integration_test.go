package storage

import (
	"context"
	"testing"
	"time"
)

func TestStockQAMariaDBPhysicalSchemaMatchesCurrentSchema(t *testing.T) {
	db := openStockQAIntegrationDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := ValidateSchema(ctx, db); err != nil {
		t.Fatalf("StockQA 物理表结构与 当前 Schema 定义不一致: %v", err)
	}
}
