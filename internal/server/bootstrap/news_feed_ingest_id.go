package bootstrap

import (
	"context"
)

func newsFeedIngestID() string {
	value, err := (researchflowIDGenerator{}).NewRef(context.Background(), "news")
	if err != nil {
		return ""
	}
	return value
}
