package storage

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/quant/research/strategy"
)

func strategyStorageDefinition(name string) strategy.Definition {
	return strategy.Definition{
		Name:              name,
		Description:       "用于验证策略定义版本持久化",
		RuleSetVersion:    "rules.v2",
		AlgorithmVersion:  "strategy-evaluator.v2",
		Rules:             []byte(`{"entry":{"combination":"all","rules":[{"rule_id":"momentum_20d_up","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0.05"}]},"exit":{"combination":"all","rules":[{"rule_id":"momentum_20d_down","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"-0.02"}]}}`),
		ParameterSchema:   []byte(`{"type":"object","properties":{"threshold":{"type":"string"}}}`),
		DefaultParameters: []byte(`{"threshold":"0.05"}`),
	}
}

func TestMySQLStrategyRepositoryPreservesImmutableVersions(t *testing.T) {
	db := openQuantIntegrationDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	repository, err := NewMySQLStrategyRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	ref := fmt.Sprintf("strategy_storage_%d", time.Now().UnixNano())
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), "DELETE FROM quant_strategy_versions WHERE strategy_ref = ?", ref)
		_, _ = db.ExecContext(context.Background(), "DELETE FROM quant_strategies WHERE strategy_ref = ?", ref)
	})

	createdAt := time.Date(2026, 12, 22, 1, 2, 3, 123000000, time.UTC)
	firstDefinition := strategyStorageDefinition("趋势策略 v1")
	first, err := repository.Create(ctx, ref, firstDefinition, createdAt)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if first.Number != 1 || first.StrategyRef != ref || first.Definition.Name != firstDefinition.Name {
		t.Fatalf("first version mismatch: %+v", first)
	}

	secondDefinition := strategyStorageDefinition("趋势策略 v2")
	secondDefinition.Description = "调整规则说明，不覆盖历史版本"
	secondAt := createdAt.Add(time.Minute)
	second, err := repository.AppendVersion(ctx, ref, 1, secondDefinition, secondAt)
	if err != nil {
		t.Fatalf("AppendVersion() error = %v", err)
	}
	if second.Number != 2 {
		t.Fatalf("new version number = %d, want 2", second.Number)
	}
	if _, err := repository.AppendVersion(ctx, ref, 1, firstDefinition, secondAt.Add(time.Minute)); !errors.Is(err, strategy.ErrVersionConflict) {
		t.Fatalf("stale AppendVersion() error = %v, want ErrVersionConflict", err)
	}

	oldVersion, err := repository.GetVersion(ctx, ref, 1)
	if err != nil {
		t.Fatalf("GetVersion(1) error = %v", err)
	}
	if oldVersion.Definition.Name != firstDefinition.Name || oldVersion.Definition.Description != firstDefinition.Description {
		t.Fatalf("old version was overwritten: %+v", oldVersion.Definition)
	}
	current, err := repository.Get(ctx, ref)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if current.CurrentVersion != 2 || current.Definition.Name != secondDefinition.Name {
		t.Fatalf("current strategy head mismatch: %+v", current)
	}
	listed, err := repository.List(ctx, nil, 10)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	found := false
	for _, item := range listed {
		if item.Ref == ref {
			found = true
			if item.CurrentVersion != 2 || item.Definition.Name != secondDefinition.Name {
				t.Fatalf("listed strategy is not current: %+v", item)
			}
		}
	}
	if !found {
		t.Fatalf("List() did not return strategy %q", ref)
	}
	var versions int
	if err := db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM quant_strategy_versions WHERE strategy_ref = ?", ref,
	).Scan(&versions); err != nil {
		t.Fatal(err)
	}
	if versions != 2 {
		t.Fatalf("persisted version count = %d, want 2", versions)
	}

	// 两个编辑同时基于版本 2 时，只允许一个事务成功追加版本 3。
	type appendResult struct {
		version strategy.Version
		err     error
	}
	results := make(chan appendResult, 2)
	for _, name := range []string{"并发编辑 A", "并发编辑 B"} {
		definition := strategyStorageDefinition(name)
		go func(value strategy.Definition) {
			version, err := repository.AppendVersion(ctx, ref, 2, value, secondAt.Add(2*time.Minute))
			results <- appendResult{version: version, err: err}
		}(definition)
	}
	successes, conflicts := 0, 0
	for index := 0; index < 2; index++ {
		result := <-results
		if result.err == nil {
			successes++
			if result.version.Number != 3 {
				t.Errorf("concurrent version number = %d, want 3", result.version.Number)
			}
		} else if errors.Is(result.err, strategy.ErrVersionConflict) {
			conflicts++
		} else {
			t.Errorf("concurrent AppendVersion() error = %v", result.err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("concurrent append successes=%d conflicts=%d, want one each", successes, conflicts)
	}
	if err := db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM quant_strategy_versions WHERE strategy_ref = ?", ref,
	).Scan(&versions); err != nil {
		t.Fatal(err)
	}
	if versions != 3 {
		t.Fatalf("persisted version count after concurrent append = %d, want 3", versions)
	}
}
