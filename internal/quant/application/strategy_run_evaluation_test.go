package application

import (
	"context"
	"errors"
	"testing"

	"example.com/stock-analysis-flow/internal/quant/factor"
	"example.com/stock-analysis-flow/internal/quant/result"
	"example.com/stock-analysis-flow/internal/quant/research/strategy"
)

type strategyRunVersionReader struct {
	version strategy.Version
	ref     string
	number  uint64
	err     error
}

func (reader *strategyRunVersionReader) GetVersion(_ context.Context, ref string, number uint64) (strategy.Version, error) {
	reader.ref = ref
	reader.number = number
	return reader.version, reader.err
}

type strategyRunResultReader struct {
	runRef    string
	envelopes []result.Envelope
	err       error
}

func (reader *strategyRunResultReader) Execute(_ context.Context, runRef string) ([]result.Envelope, error) {
	reader.runRef = runRef
	return reader.envelopes, reader.err
}

func newStrategyRunFactorEnvelope(t *testing.T, securityID, value string) result.Envelope {
	t.Helper()
	metricValue := value
	payload, err := result.NewFactorPayload(factor.DecimalQuantMetric{
		MetricCode: "momentum_20d", Value: &metricValue, Unit: "ratio", Period: "20d",
		SystemAsOf: testStrategySystemAsOf, QualityStatus: factor.QualityValid,
		MetricStatus: factor.StatusAvailable, CalculationVersion: "1.0.0", SampleCount: 21,
	})
	if err != nil {
		t.Fatal(err)
	}
	envelope := buildStrategyTestEnvelope(t, "factor", "1.0.0", "1.0.0", "20d", "completed", payload)
	envelope.SecurityID = securityID
	return envelope
}

func TestEvaluateStrategyForRunUsesExactStrategyVersionAndAssociatedResults(t *testing.T) {
	version := testStrategyVersion(strategy.CombineAll)
	versionReader := &strategyRunVersionReader{version: version}
	resultReader := &strategyRunResultReader{
		envelopes: []result.Envelope{
			newStrategyRunFactorEnvelope(t, testStrategySecurityID, "0.080000000001"),
		},
	}
	usecase, err := NewEvaluateStrategyForRun(versionReader, resultReader, newTestStrategyEvaluator(t))
	if err != nil {
		t.Fatal(err)
	}

	evaluation, err := usecase.Execute(context.Background(), "run_123", version.StrategyRef, version.Number)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if versionReader.ref != version.StrategyRef || versionReader.number != version.Number ||
		resultReader.runRef != "run_123" {
		t.Fatalf("use case did not read the requested strategy version and Run: strategy=%+v resultRun=%q", versionReader, resultReader.runRef)
	}
	if evaluation.RunRef != "run_123" || evaluation.StrategyRef != version.StrategyRef ||
		evaluation.StrategyVersion != version.Number || evaluation.Status != StrategyEvaluationMatched {
		t.Fatalf("unexpected Run strategy evaluation: %+v", evaluation)
	}
	if len(evaluation.RuleResults) != 1 ||
		evaluation.RuleResults[0].ResultID != resultReader.envelopes[0].ResultID ||
		evaluation.RuleResults[0].ResultType != "factor" {
		t.Fatalf("evaluation lost its source Result identity: %+v", evaluation.RuleResults)
	}
}

func TestEvaluateStrategyForRunRejectsMixedSecurityContext(t *testing.T) {
	version := testStrategyVersion(strategy.CombineAll)
	versionReader := &strategyRunVersionReader{version: version}
	resultReader := &strategyRunResultReader{envelopes: []result.Envelope{
		newStrategyRunFactorEnvelope(t, testStrategySecurityID, "0.08"),
		newStrategyRunFactorEnvelope(t, "000001.SZ", "0.09"),
	}}
	usecase, err := NewEvaluateStrategyForRun(versionReader, resultReader, newTestStrategyEvaluator(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := usecase.Execute(context.Background(), "run_123", version.StrategyRef, version.Number); !errors.Is(err, ErrStrategyEvaluationInput) {
		t.Fatalf("mixed security error = %v, want ErrStrategyEvaluationInput", err)
	}
}

func TestEvaluateStrategyForRunRejectsRunWithoutIndicatorOrFactorResults(t *testing.T) {
	version := testStrategyVersion(strategy.CombineAll)
	versionReader := &strategyRunVersionReader{version: version}
	resultReader := &strategyRunResultReader{}
	usecase, err := NewEvaluateStrategyForRun(versionReader, resultReader, newTestStrategyEvaluator(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := usecase.Execute(context.Background(), "run_123", version.StrategyRef, version.Number); !errors.Is(err, ErrStrategyEvaluationInput) {
		t.Fatalf("empty metric result error = %v, want ErrStrategyEvaluationInput", err)
	}
}

func TestEvaluateStrategyForRunPropagatesResultReadFailure(t *testing.T) {
	version := testStrategyVersion(strategy.CombineAll)
	readErr := errors.New("Run result read failed")
	versionReader := &strategyRunVersionReader{version: version}
	resultReader := &strategyRunResultReader{err: readErr}
	usecase, err := NewEvaluateStrategyForRun(versionReader, resultReader, newTestStrategyEvaluator(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := usecase.Execute(context.Background(), "run_123", version.StrategyRef, version.Number); !errors.Is(err, readErr) {
		t.Fatalf("result read error = %v, want original error", err)
	}
}

func TestEvaluateStrategyForRunRejectsRepositoryReturningAnotherVersion(t *testing.T) {
	version := testStrategyVersion(strategy.CombineAll)
	versionReader := &strategyRunVersionReader{version: version}
	versionReader.version.Number++
	usecase, err := NewEvaluateStrategyForRun(versionReader, &strategyRunResultReader{}, newTestStrategyEvaluator(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := usecase.Execute(context.Background(), "run_123", version.StrategyRef, version.Number); !errors.Is(err, ErrStrategyEvaluationInput) {
		t.Fatalf("wrong strategy version error = %v, want ErrStrategyEvaluationInput", err)
	}
}

