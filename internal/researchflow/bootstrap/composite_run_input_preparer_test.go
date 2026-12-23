package bootstrap

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

type runInputPreparerFunc func(context.Context, time.Time, string, string, string, json.RawMessage) (json.RawMessage, error)

func (fn runInputPreparerFunc) PrepareCreateRunParameters(
	ctx context.Context, asOf time.Time, key, ref, version string, raw json.RawMessage,
) (json.RawMessage, error) {
	return fn(ctx, asOf, key, ref, version, raw)
}

func TestCompositeCreateRunInputPreparerPreservesChangesFromEachModule(t *testing.T) {
	news := runInputPreparerFunc(func(_ context.Context, _ time.Time, _, _, _ string, raw json.RawMessage) (json.RawMessage, error) {
		var value map[string]any
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, err
		}
		value["news_prepared"] = true
		return json.Marshal(value)
	})
	quant := runInputPreparerFunc(func(_ context.Context, _ time.Time, _, _, _ string, raw json.RawMessage) (json.RawMessage, error) {
		var value map[string]any
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, err
		}
		value["quant_prepared"] = true
		return json.Marshal(value)
	})
	preparer := NewCompositeCreateRunInputPreparer(news, quant)
	prepared, err := preparer.PrepareCreateRunParameters(context.Background(), time.Time{}, "", "", "", json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]bool
	if err := json.Unmarshal(prepared, &result); err != nil {
		t.Fatal(err)
	}
	if !result["news_prepared"] || !result["quant_prepared"] {
		t.Fatalf("composed preparers overwrote each other's changes: %+v", result)
	}
}
