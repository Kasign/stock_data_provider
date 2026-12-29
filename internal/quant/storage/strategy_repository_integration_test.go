package storage

import (
	"context"
	"fmt"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/quant/research/strategy"
)

func strategyStorageDefinition(name string) strategy.Definition {
	return strategy.Definition{
		Name: name, Description: "用于验证当前策略定义持久化",
		RuleSetVersion: "rules.v2", AlgorithmVersion: "strategy-evaluator.v2",
		Rules:             []byte(`{"entry":{"combination":"all","rules":[{"rule_id":"momentum_20d_up","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0.05"}]},"exit":{"combination":"all","rules":[{"rule_id":"momentum_20d_down","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"-0.02"}]}}`),
		ParameterSchema:   []byte(`{"type":"object","properties":{"threshold":{"type":"string"}}}`),
		DefaultParameters: []byte(`{"threshold":"0.05"}`),
	}
}

func TestMySQLStrategyRepositoryOverwritesCurrentDefinition(t *testing.T) {
	db := openQuantIntegrationDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	repository, err := NewMySQLStrategyRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	ref := fmt.Sprintf("strategy_storage_%d", time.Now().UnixNano())
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), "DELETE FROM quant_strategies WHERE strategy_ref = ?", ref)
	})
	createdAt := time.Date(2026, 12, 22, 1, 2, 3, 123000000, time.UTC)
	firstDefinition := strategyStorageDefinition("趋势策略")
	created, err := repository.Create(ctx, ref, firstDefinition, createdAt)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if created.Ref != ref || created.Definition.Name != firstDefinition.Name {
		t.Fatalf("created strategy mismatch: %+v", created)
	}

	updatedDefinition := strategyStorageDefinition("更新后的趋势策略")
	updatedAt := createdAt.Add(time.Minute)
	updated, err := repository.Update(ctx, ref, updatedDefinition, updatedAt)
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if updated.Ref != ref || updated.Definition.Name != updatedDefinition.Name || !updated.UpdatedAt.Equal(updatedAt) {
		t.Fatalf("updated strategy mismatch: %+v", updated)
	}
	current, err := repository.Get(ctx, ref)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if current.Definition.Name != updatedDefinition.Name {
		t.Fatalf("Get() returned stale definition: %+v", current)
	}
	listed, err := repository.List(ctx, nil, 10)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	found := false
	for _, item := range listed {
		if item.Ref == ref {
			found = true
			if item.Name != updatedDefinition.Name {
				t.Fatalf("List() returned stale definition: %+v", item)
			}
		}
	}
	if !found {
		t.Fatalf("List() did not return strategy %q", ref)
	}
	var rows int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM quant_strategies WHERE strategy_ref = ?", ref).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Fatalf("strategy rows = %d, want 1", rows)
	}
}
