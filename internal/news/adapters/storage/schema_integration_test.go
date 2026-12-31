package storage

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

func TestNewsMariaDBPhysicalSchemaMatchesCurrentSchema(t *testing.T) {
	dsn := os.Getenv("NEWS_MARIADB_TEST_DSN")
	if dsn == "" {
		t.Skip("set NEWS_MARIADB_TEST_DSN to run News MariaDB schema integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(4)
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("MariaDB ping failed: %v", err)
	}
	if err := applyNewsSchemaForTest(ctx, db); err != nil {
		t.Fatalf("initialize News schema: %v", err)
	}
	if err := ValidateSchema(ctx, db); err != nil {
		t.Fatalf("News physical schema does not match current SchemaStatements: %v", err)
	}
}
