package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/quant/research/strategy"
)

type strategyRepositoryStub struct {
	created     strategy.Strategy
	updated     strategy.Strategy
	createErr   error
	updateErr   error
	createCalls int
	updateCalls int
}

func (stub *strategyRepositoryStub) Create(_ context.Context, ref string, definition strategy.Definition, at time.Time) (strategy.Strategy, error) {
	stub.createCalls++
	stub.created = strategy.Strategy{Ref: ref, CreatedAt: at, UpdatedAt: at, Definition: definition}
	return stub.created, stub.createErr
}
func (stub *strategyRepositoryStub) Update(_ context.Context, ref string, definition strategy.Definition, at time.Time) (strategy.Strategy, error) {
	stub.updateCalls++
	stub.updated = strategy.Strategy{Ref: ref, UpdatedAt: at, Definition: definition}
	return stub.updated, stub.updateErr
}
func (stub *strategyRepositoryStub) Get(context.Context, string) (strategy.Strategy, error) {
	return strategy.Strategy{}, nil
}
func (stub *strategyRepositoryStub) List(context.Context, *strategy.Cursor, int) ([]strategy.Strategy, error) {
	return nil, nil
}

func applicationStrategyDefinition() strategy.Definition {
	return strategy.Definition{
		Name: "趋势策略", RuleSetVersion: "rules.v2", AlgorithmVersion: StrategyEvaluatorAlgorithmVersion,
		Rules:           []byte(`{"entry":{"combination":"all","rules":[{"rule_id":"momentum_20d_up","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0.05"}]},"exit":{"combination":"all","rules":[{"rule_id":"momentum_20d_down","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"-0.02"}]}}`),
		ParameterSchema: []byte(`{"type":"object"}`), DefaultParameters: []byte(`{}`),
	}
}

func TestStrategyDefinitionsServiceCreatesServerGeneratedReference(t *testing.T) {
	repository := &strategyRepositoryStub{}
	now := time.Date(2026, 12, 22, 1, 2, 3, 0, time.FixedZone("UTC+8", 8*60*60))
	service, err := NewStrategyDefinitionsService(repository, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	created, err := service.Create(context.Background(), applicationStrategyDefinition())
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if repository.createCalls != 1 || len(created.Ref) != len("strategy_")+32 || created.CreatedAt.Location() != time.UTC {
		t.Fatalf("created strategy identity/time mismatch: %+v", created)
	}
}

func TestStrategyDefinitionsServiceRejectsInvalidDefinitionBeforeStorage(t *testing.T) {
	repository := &strategyRepositoryStub{}
	service, err := NewStrategyDefinitionsService(repository, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	definition := applicationStrategyDefinition()
	definition.Rules = []byte(`{}`)
	if _, err := service.Create(context.Background(), definition); !errors.Is(err, strategy.ErrInvalidDefinition) {
		t.Fatalf("Create() error = %v, want ErrInvalidDefinition", err)
	}
	if repository.createCalls != 0 {
		t.Fatal("invalid strategy definition reached Repository")
	}
}

func TestStrategyDefinitionsServiceOverwritesCurrentDefinition(t *testing.T) {
	repository := &strategyRepositoryStub{}
	service, err := NewStrategyDefinitionsService(repository, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	definition := applicationStrategyDefinition()
	definition.Name = "更新后的策略"
	updated, err := service.Update(context.Background(), "strategy_0123456789abcdef", definition)
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if repository.updateCalls != 1 || updated.Definition.Name != definition.Name {
		t.Fatalf("Update() did not overwrite current definition: %+v", updated)
	}
}
