package bootstrap

import "testing"

func TestNewRepositoryRequiresDatabase(t *testing.T) {
	if _, err := NewRepository(nil); err == nil {
		t.Fatal("News Repository accepted a nil database")
	}
}
