package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/quant/research/strategy"
)

type strategyRepositoryStub struct {
	created     strategy.Version
	appended    strategy.Version
	createErr   error
	appendErr   error
	createCalls int
	appendCalls int
}

func (stub *strategyRepositoryStub) Create(_ context.Context, ref string, definition strategy.Definition, at time.Time) (strategy.Version, error) {
	stub.createCalls++
	stub.created = strategy.Version{StrategyRef: ref, Number: 1, CreatedAt: at, Definition: definition}
	return stub.created, stub.createErr
}
func (stub *strategyRepositoryStub) AppendVersion(_ context.Context, ref string, expected uint64, definition strategy.Definition, at time.Time) (strategy.Version, error) {
	stub.appendCalls++
	stub.appended = strategy.Version{StrategyRef: ref, Number: expected + 1, CreatedAt: at, Definition: definition}
	return stub.appended, stub.appendErr
}
func (stub *strategyRepositoryStub) Get(context.Context, string) (strategy.Strategy, error) {
	return strategy.Strategy{}, nil
}
func (stub *strategyRepositoryStub) GetVersion(context.Context, string, uint64) (strategy.Version, error) {
	return strategy.Version{}, nil
}
func (stub *strategyRepositoryStub) List(context.Context, *strategy.Cursor, int) ([]strategy.Strategy, error) {
	return nil, nil
}

func applicationStrategyDefinition() strategy.Definition {
	return strategy.Definition{
		Name:              "趋势策略",
		RuleSetVersion:    "rules.v2",
		AlgorithmVersion:  StrategyEvaluatorAlgorithmVersion,
		Rules:             []byte(`{"entry":{"combination":"all","rules":[{"rule_id":"momentum_20d_up","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gt","threshold":"0.05"}]},"exit":{"combination":"all","rules":[{"rule_id":"momentum_20d_down","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"lt","threshold":"-0.02"}]}}`),
		ParameterSchema:   []byte(`{"type":"object"}`),
		DefaultParameters: []byte(`{}`),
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
	if repository.createCalls != 1 || created.Number != 1 ||
		len(created.StrategyRef) != len("strategy_")+32 || created.CreatedAt.Location() != time.UTC {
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

func TestStrategyDefinitionsServiceAppendsAgainstExpectedVersion(t *testing.T) {
	repository := &strategyRepositoryStub{appendErr: strategy.ErrVersionConflict}
	service, err := NewStrategyDefinitionsService(repository, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.AppendVersion(context.Background(), "strategy_0123456789abcdef", 2, applicationStrategyDefinition())
	if !errors.Is(err, strategy.ErrVersionConflict) || repository.appendCalls != 1 {
		t.Fatalf("AppendVersion() error=%v calls=%d", err, repository.appendCalls)
	}
}
