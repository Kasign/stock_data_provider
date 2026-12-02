package bootstrap

import "testing"

func TestQuantStageAdapterFactoriesRequireDependencies(t *testing.T) {
	t.Run("SMA20", func(t *testing.T) {
		if _, err := NewSMA20StageAdapter(nil, nil, nil, nil); err == nil {
			t.Fatal("SMA20 Stage factory accepted incomplete dependencies")
		}
	})
	t.Run("Factor", func(t *testing.T) {
		if _, err := NewFactorStageAdapter(nil, nil, nil, nil); err == nil {
			t.Fatal("Factor Stage factory accepted incomplete dependencies")
		}
	})
	t.Run("Trend", func(t *testing.T) {
		if _, err := NewTrendStageAdapter(nil, nil, nil, nil); err == nil {
			t.Fatal("Trend Stage factory accepted incomplete dependencies")
		}
	})
	t.Run("Risk", func(t *testing.T) {
		if _, err := NewRiskStageAdapter(nil, nil, nil, nil, nil, nil, nil, nil, nil); err == nil {
			t.Fatal("Risk Stage factory accepted incomplete dependencies")
		}
	})
}
