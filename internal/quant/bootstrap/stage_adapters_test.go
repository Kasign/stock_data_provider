package bootstrap

import "testing"

func TestQuantStageAdapterFactoriesRequireDependencies(t *testing.T) {
	t.Run("SMA20", func(t *testing.T) {
		if _, err := newSMA20StageAdapter(nil, nil, nil, nil); err == nil {
			t.Fatal("SMA20 Stage factory accepted incomplete dependencies")
		}
	})
	t.Run("Factor", func(t *testing.T) {
		if _, err := newFactorStageAdapter(nil, nil, nil, nil); err == nil {
			t.Fatal("Factor Stage factory accepted incomplete dependencies")
		}
	})
	t.Run("Trend", func(t *testing.T) {
		if _, err := newTrendStageAdapter(nil, nil, nil, nil); err == nil {
			t.Fatal("Trend Stage factory accepted incomplete dependencies")
		}
	})
	t.Run("Risk", func(t *testing.T) {
		if _, err := newRiskStageAdapter(nil, nil, nil, nil, nil, nil, nil, nil, nil); err == nil {
			t.Fatal("Risk Stage factory accepted incomplete dependencies")
		}
	})
}
