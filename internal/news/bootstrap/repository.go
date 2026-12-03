package bootstrap

import (
	"database/sql"
	"errors"

	newsstorage "example.com/stock-analysis-flow/internal/news/adapters/storage"
	newscontract "example.com/stock-analysis-flow/internal/news/contract"
)

var _ newscontract.Repository = (*newsstorage.MySQLRepository)(nil)

// NewRepository creates the News-owned SQL adapter over the borrowed Root database pool.
func NewRepository(db *sql.DB) (newscontract.Repository, error) {
	if db == nil {
		return nil, errors.New("News Repository requires a SQL database")
	}
	return newsstorage.NewMySQLRepository(db)
}
