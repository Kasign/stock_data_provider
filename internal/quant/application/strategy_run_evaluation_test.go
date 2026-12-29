package application

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/quant/factor"
	"example.com/stock-analysis-flow/internal/quant/manifest"
	"example.com/stock-analysis-flow/internal/quant/research/strategy"
	"example.com/stock-analysis-flow/internal/quant/result"
	"example.com/stock-analysis-flow/internal/quant/risk"
)

type strategyRunStageReader struct {
	set RunStageSet
	err error
}

func (reader *strategyRunStageReader) GetRunStages(_ context.Context, runRef string) (RunStageSet, error) {
	if reader.err != nil {
		return RunStageSet{}, reader.err
	}
	if reader.set.RunRef == "" {
		reader.set.RunRef = runRef
	}
	return reader.set, nil
}

func strategyRunSystemAsOf() time.Time {
	return time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)
}

func newCompletedStrategyRunReader() *strategyRunStageReader {
	return &strategyRunStageReader{set: RunStageSet{
		RunStatus: "succeeded", SystemAsOf: strategyRunSystemAsOf(),
	}}
}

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

func newStrategyRunFactorEnvelope(t *testing.T, securityID, tradeDate, systemAsOf, value string) result.Envelope {
	t.Helper()
	metricValue := value
	payload, err := result.NewFactorPayload(factor.DecimalQuantMetric{
		MetricCode: "momentum_20d", Value: &metricValue, Unit: "ratio", Period: "20d",
		SystemAsOf: systemAsOf, QualityStatus: factor.QualityValid,
		MetricStatus: factor.StatusAvailable, CalculationVersion: "1.0.0", SampleCount: 21,
	})
	if err != nil {
		t.Fatal(err)
	}
	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	asOf, err := time.Parse(time.RFC3339Nano, systemAsOf)
	if err != nil {
		t.Fatal(err)
	}
	// 测试夹具也按真实生产路径构造 Manifest，避免通过修改 Envelope 字段制造不符合真实读取条件的数据。
	source, err := manifest.BuildWithPayload(manifest.Input{
		ResultType: "factor", Scope: "stock", SecurityID: securityID,
		TradeDate: tradeDate, Period: "20d", QualityStatus: "valid",
		ResultStatus: "completed", SchemaVersion: result.EnvelopeSchemaVersion,
		PayloadSchemaVersion: "1.0.0", AlgorithmVersion: "1.0.0",
		ParameterFingerprint: "sha256:strategy-run-fixture", SystemAsOf: asOf,
		InputSnapshotRefs: []string{"snapshot:strategy-run-fixture"},
	}, payloadJSON)
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := result.BuildEnvelope(source, "authorization-ref:trusted-reader", payload)
	if err != nil {
		t.Fatal(err)
	}
	return envelope
}

// newStrategyRunRiskEnvelope 构造一份没有策略指标、但能确认 Run 证券身份的 Risk Result。
func newStrategyRunRiskEnvelope(t *testing.T, securityID, tradeDate, systemAsOf string) result.Envelope {
	t.Helper()
	decision, err := result.NewRiskPayload(risk.Decision{
		DecisionID:     "risk-decision-strategy-run-fixture",
		Status:         risk.DecisionUnknown,
		RuleSetVersion: "risk-rules.v1",
		EvaluatedAt:    "2026-12-21T15:00:01Z",
		SystemAsOf:     systemAsOf,
		Reasons: []risk.Reason{{
			Code: "fixture_missing_fact", Severity: risk.SeverityBlock,
			Status: risk.ReasonUnknown, SafeMessage: "fixture risk fact is unknown",
			EvidenceRefs: []string{},
		}},
		InputRefs: []string{"snapshot:strategy-run-risk-fixture"},
	})
	if err != nil {
		t.Fatal(err)
	}
	payloadJSON, err := json.Marshal(decision)
	if err != nil {
		t.Fatal(err)
	}
	asOf, err := time.Parse(time.RFC3339Nano, systemAsOf)
	if err != nil {
		t.Fatal(err)
	}
	source, err := manifest.BuildWithPayload(manifest.Input{
		ResultType: "risk", Scope: "stock", SecurityID: securityID,
		TradeDate: tradeDate, Period: "1d", QualityStatus: "valid",
		ResultStatus: "completed", SchemaVersion: result.EnvelopeSchemaVersion,
		PayloadSchemaVersion: "1.0.0", AlgorithmVersion: "risk-rules.v1",
		ParameterFingerprint: "sha256:strategy-run-risk-fixture", SystemAsOf: asOf,
		InputSnapshotRefs: []string{"snapshot:strategy-run-risk-fixture"},
	}, payloadJSON)
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := result.BuildEnvelope(source, "authorization-ref:trusted-reader", decision)
	if err != nil {
		t.Fatal(err)
	}
	return envelope
}

func TestEvaluateStrategyForRunUsesExactStrategyVersionAndAssociatedResults(t *testing.T) {
	version := testStrategyVersion(strategy.CombineAll)
	versionReader := &strategyRunVersionReader{version: version}
	resultReader := &strategyRunResultReader{
		envelopes: []result.Envelope{
			newStrategyRunFactorEnvelope(t, testStrategySecurityID, testStrategyTradeDate, testStrategySystemAsOf, "0.080000000001"),
		},
	}
	usecase, err := NewEvaluateStrategyForRun(versionReader, newCompletedStrategyRunReader(), resultReader, newTestStrategyEvaluator(t))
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
	if len(evaluation.RuleResults) != 2 ||
		evaluation.RuleResults[0].Group != "entry" ||
		evaluation.RuleResults[0].ResultID != resultReader.envelopes[0].ResultID ||
		evaluation.RuleResults[0].ResultType != "factor" ||
		evaluation.RuleResults[1].Group != "exit" ||
		evaluation.RuleResults[1].ResultID != resultReader.envelopes[0].ResultID {
		t.Fatalf("evaluation lost its source Result identity: %+v", evaluation.RuleResults)
	}
}

func TestEvaluateStrategyForRunExecutesInsideItsRunningStage(t *testing.T) {
	version := testStrategyVersion(strategy.CombineAll)
	versionReader := &strategyRunVersionReader{version: version}
	runReader := &strategyRunStageReader{set: RunStageSet{
		RunStatus: "running", SystemAsOf: strategyRunSystemAsOf(),
		Stages: []RunStageSnapshot{{
			RunRef: "run_123", Ref: "stage_strategy_1",
			Code: StrategyEvaluationStageCode, Status: "running",
		}},
	}}
	resultReader := &strategyRunResultReader{envelopes: []result.Envelope{
		newStrategyRunFactorEnvelope(t, testStrategySecurityID, testStrategyTradeDate, testStrategySystemAsOf, "0.080000000001"),
	}}
	usecase, err := NewEvaluateStrategyForRun(versionReader, runReader, resultReader, newTestStrategyEvaluator(t))
	if err != nil {
		t.Fatal(err)
	}

	evaluation, err := usecase.ExecuteForStage(
		context.Background(), "run_123", "stage_strategy_1", version.StrategyRef, version.Number,
	)
	if err != nil {
		t.Fatalf("ExecuteForStage() error = %v", err)
	}
	if evaluation.RunRef != "run_123" || evaluation.Status != StrategyEvaluationMatched ||
		resultReader.runRef != "run_123" {
		t.Fatalf("strategy Stage did not evaluate the persisted Run results: evaluation=%+v resultRun=%q", evaluation, resultReader.runRef)
	}
}

func TestEvaluateStrategyForRunUsesFrozenDefinitionWithoutRepositoryRead(t *testing.T) {
	version := testStrategyVersion(strategy.CombineAll)
	versionReader := &strategyRunVersionReader{version: version}
	runReader := &strategyRunStageReader{set: RunStageSet{
		RunStatus: "running", SystemAsOf: strategyRunSystemAsOf(),
		Stages: []RunStageSnapshot{{
			RunRef: "run_123", Ref: "stage_strategy_snapshot",
			Code: StrategyEvaluationStageCode, Status: "running",
		}},
	}}
	resultReader := &strategyRunResultReader{envelopes: []result.Envelope{
		newStrategyRunFactorEnvelope(t, testStrategySecurityID, testStrategyTradeDate, testStrategySystemAsOf, "0.080000000001"),
	}}
	usecase, err := NewEvaluateStrategyForRun(versionReader, runReader, resultReader, newTestStrategyEvaluator(t))
	if err != nil {
		t.Fatal(err)
	}

	evaluation, err := usecase.ExecuteForStageWithDefinition(
		context.Background(), "run_123", "stage_strategy_snapshot",
		version.StrategyRef, version.Number, version.Definition,
	)
	if err != nil {
		t.Fatalf("ExecuteForStageWithDefinition() error = %v", err)
	}
	if versionReader.ref != "" || versionReader.number != 0 {
		t.Fatalf("frozen Stage evaluation unexpectedly read strategy repository: %+v", versionReader)
	}
	if evaluation.RunRef != "run_123" || evaluation.StrategyRef != version.StrategyRef ||
		evaluation.Status != StrategyEvaluationMatched {
		t.Fatalf("frozen strategy definition was not evaluated: %+v", evaluation)
	}
}

func TestEvaluateStrategyForRunRejectsUnrelatedOrInactiveStage(t *testing.T) {
	version := testStrategyVersion(strategy.CombineAll)
	cases := []struct {
		name string
		run  RunStageSet
		ref  string
	}{
		{
			name: "another stage code",
			run: RunStageSet{RunStatus: "running", Stages: []RunStageSnapshot{{
				RunRef: "run_123", Ref: "stage_other", Code: "quant.factor", Status: "running",
			}}},
			ref: "stage_other",
		},
		{
			name: "stage is not running",
			run: RunStageSet{RunStatus: "running", Stages: []RunStageSnapshot{{
				RunRef: "run_123", Ref: "stage_strategy_1", Code: StrategyEvaluationStageCode, Status: "queued",
			}}},
			ref: "stage_strategy_1",
		},
		{
			name: "running stage already has output",
			run: func() RunStageSet {
				outputRef := "output_already_written"
				return RunStageSet{RunStatus: "running", Stages: []RunStageSnapshot{{
					RunRef: "run_123", Ref: "stage_strategy_1", Code: StrategyEvaluationStageCode,
					Status: "running", OutputRef: &outputRef,
				}}}
			}(),
			ref: "stage_strategy_1",
		},
		{
			name: "stage belongs to another run",
			run: RunStageSet{RunStatus: "running", Stages: []RunStageSnapshot{{
				RunRef: "run_other", Ref: "stage_strategy_1", Code: StrategyEvaluationStageCode, Status: "running",
			}}},
			ref: "stage_strategy_1",
		},
		{
			name: "run is already terminal",
			run: RunStageSet{RunStatus: "succeeded", Stages: []RunStageSnapshot{{
				RunRef: "run_123", Ref: "stage_strategy_1", Code: StrategyEvaluationStageCode, Status: "running",
			}}},
			ref: "stage_strategy_1",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			versionReader := &strategyRunVersionReader{version: version}
			runSet := testCase.run
			runSet.SystemAsOf = strategyRunSystemAsOf()
			runReader := &strategyRunStageReader{set: runSet}
			resultReader := &strategyRunResultReader{envelopes: []result.Envelope{
				newStrategyRunFactorEnvelope(t, testStrategySecurityID, testStrategyTradeDate, testStrategySystemAsOf, "0.08"),
			}}
			usecase, err := NewEvaluateStrategyForRun(versionReader, runReader, resultReader, newTestStrategyEvaluator(t))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := usecase.ExecuteForStage(
				context.Background(), "run_123", testCase.ref, version.StrategyRef, version.Number,
			); !errors.Is(err, ErrStrategyEvaluationInput) {
				t.Fatalf("ExecuteForStage() error = %v, want ErrStrategyEvaluationInput", err)
			}
			if resultReader.runRef != "" {
				t.Fatalf("untrusted Stage reached Quant Result reader: %q", resultReader.runRef)
			}
		})
	}
}

func TestEvaluateStrategyForRunRejectsMixedSecurityContext(t *testing.T) {
	version := testStrategyVersion(strategy.CombineAll)
	versionReader := &strategyRunVersionReader{version: version}
	resultReader := &strategyRunResultReader{envelopes: []result.Envelope{
		newStrategyRunFactorEnvelope(t, testStrategySecurityID, testStrategyTradeDate, testStrategySystemAsOf, "0.08"),
		newStrategyRunFactorEnvelope(t, "000001.SZ", testStrategyTradeDate, testStrategySystemAsOf, "0.09"),
	}}
	usecase, err := NewEvaluateStrategyForRun(versionReader, newCompletedStrategyRunReader(), resultReader, newTestStrategyEvaluator(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := usecase.Execute(context.Background(), "run_123", version.StrategyRef, version.Number); !errors.Is(err, ErrStrategyEvaluationInput) {
		t.Fatalf("mixed security error = %v, want ErrStrategyEvaluationInput", err)
	}
}

// Risk 的业务交易日可以晚于日线指标的最后交易日；有指标时策略日期应以指标结果为准。
func TestEvaluateStrategyForRunUsesMetricDateWhenRiskDateDiffers(t *testing.T) {
	version := testStrategyVersion(strategy.CombineAll)
	versionReader := &strategyRunVersionReader{version: version}
	resultReader := &strategyRunResultReader{envelopes: []result.Envelope{
		newStrategyRunRiskEnvelope(t, testStrategySecurityID, "2026-12-25", testStrategySystemAsOf),
		newStrategyRunFactorEnvelope(t, testStrategySecurityID, testStrategyTradeDate, testStrategySystemAsOf, "0.08"),
	}}
	usecase, err := NewEvaluateStrategyForRun(
		versionReader, newCompletedStrategyRunReader(), resultReader, newTestStrategyEvaluator(t),
	)
	if err != nil {
		t.Fatal(err)
	}

	evaluation, err := usecase.Execute(context.Background(), "run_123", version.StrategyRef, version.Number)
	if err != nil {
		t.Fatalf("Risk date must not override the actual metric date: %v", err)
	}
	if evaluation.SecurityID != testStrategySecurityID || evaluation.TradeDate != testStrategyTradeDate {
		t.Fatalf("strategy identity = %s/%s, want metric identity %s/%s",
			evaluation.SecurityID, evaluation.TradeDate, testStrategySecurityID, testStrategyTradeDate)
	}
}

func TestEvaluateStrategyForRunRejectsMixedTradeDateAndPIT(t *testing.T) {
	version := testStrategyVersion(strategy.CombineAll)
	cases := []struct {
		name       string
		tradeDate  string
		systemAsOf string
	}{
		{name: "trade date", tradeDate: "2026-12-20", systemAsOf: testStrategySystemAsOf},
		{name: "system as of", tradeDate: testStrategyTradeDate, systemAsOf: "2026-12-21T14:59:59Z"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			versionReader := &strategyRunVersionReader{version: version}
			resultReader := &strategyRunResultReader{envelopes: []result.Envelope{
				newStrategyRunFactorEnvelope(t, testStrategySecurityID, testStrategyTradeDate, testStrategySystemAsOf, "0.08"),
				newStrategyRunFactorEnvelope(t, testStrategySecurityID, testCase.tradeDate, testCase.systemAsOf, "0.09"),
			}}
			usecase, err := NewEvaluateStrategyForRun(versionReader, newCompletedStrategyRunReader(), resultReader, newTestStrategyEvaluator(t))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := usecase.Execute(context.Background(), "run_123", version.StrategyRef, version.Number); !errors.Is(err, ErrStrategyEvaluationInput) {
				t.Fatalf("mixed context error = %v, want ErrStrategyEvaluationInput", err)
			}
		})
	}
}

func TestEvaluateStrategyForRunRejectsNonTerminalAndFailedRuns(t *testing.T) {
	version := testStrategyVersion(strategy.CombineAll)
	for _, status := range []string{"created", "queued", "running", "cancelling", "failed", "cancelled", ""} {
		t.Run(status, func(t *testing.T) {
			versionReader := &strategyRunVersionReader{version: version}
			resultReader := &strategyRunResultReader{envelopes: []result.Envelope{
				newStrategyRunFactorEnvelope(t, testStrategySecurityID, testStrategyTradeDate, testStrategySystemAsOf, "0.08"),
			}}
			runReader := &strategyRunStageReader{set: RunStageSet{
				RunStatus: status, SystemAsOf: strategyRunSystemAsOf(),
			}}
			usecase, err := NewEvaluateStrategyForRun(versionReader, runReader, resultReader, newTestStrategyEvaluator(t))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := usecase.Execute(context.Background(), "run_123", version.StrategyRef, version.Number); !errors.Is(err, ErrStrategyEvaluationInput) {
				t.Fatalf("Run status %q error = %v, want ErrStrategyEvaluationInput", status, err)
			}
			if resultReader.runRef != "" {
				t.Fatalf("results were read before Run status was accepted: %q", resultReader.runRef)
			}
		})
	}
}

func TestEvaluateStrategyForRunAllowsPartialTerminalRun(t *testing.T) {
	version := testStrategyVersion(strategy.CombineAll)
	versionReader := &strategyRunVersionReader{version: version}
	runReader := &strategyRunStageReader{set: RunStageSet{
		RunStatus: "partial", SystemAsOf: strategyRunSystemAsOf(),
	}}
	resultReader := &strategyRunResultReader{envelopes: []result.Envelope{
		newStrategyRunFactorEnvelope(t, testStrategySecurityID, testStrategyTradeDate, testStrategySystemAsOf, "0.08"),
	}}
	usecase, err := NewEvaluateStrategyForRun(versionReader, runReader, resultReader, newTestStrategyEvaluator(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := usecase.Execute(context.Background(), "run_123", version.StrategyRef, version.Number); err != nil {
		t.Fatalf("partial terminal Run should be evaluable when required metrics are present: %v", err)
	}
}

func TestEvaluateStrategyForRunRejectsRunReaderReturningAnotherRun(t *testing.T) {
	version := testStrategyVersion(strategy.CombineAll)
	runReader := &strategyRunStageReader{set: RunStageSet{RunRef: "run_other", RunStatus: "succeeded"}}
	resultReader := &strategyRunResultReader{}
	usecase, err := NewEvaluateStrategyForRun(&strategyRunVersionReader{version: version}, runReader, resultReader, newTestStrategyEvaluator(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := usecase.Execute(context.Background(), "run_123", version.StrategyRef, version.Number); !errors.Is(err, ErrStrategyEvaluationInput) {
		t.Fatalf("wrong Run identity error = %v, want ErrStrategyEvaluationInput", err)
	}
	if resultReader.runRef != "" {
		t.Fatalf("results were read for a mismatched Run: %q", resultReader.runRef)
	}
}

func TestEvaluateStrategyForRunRejectsResultOutsideFrozenRunSystemAsOf(t *testing.T) {
	version := testStrategyVersion(strategy.CombineAll)
	versionReader := &strategyRunVersionReader{version: version}
	// Result 与 Run 的时点只差一秒，但这已经是另一次研究的 PIT 边界，不能混用。
	resultReader := &strategyRunResultReader{envelopes: []result.Envelope{
		newStrategyRunFactorEnvelope(t, testStrategySecurityID, testStrategyTradeDate,
			"2026-12-21T14:59:59Z", "0.08"),
	}}
	usecase, err := NewEvaluateStrategyForRun(
		versionReader, newCompletedStrategyRunReader(), resultReader, newTestStrategyEvaluator(t),
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := usecase.Execute(
		context.Background(), "run_123", version.StrategyRef, version.Number,
	); !errors.Is(err, ErrStrategyEvaluationInput) {
		t.Fatalf("mismatched Run/Result SystemAsOf error = %v, want ErrStrategyEvaluationInput", err)
	}
}

func TestEvaluateStrategyForRunRejectsMissingFrozenRunSystemAsOf(t *testing.T) {
	version := testStrategyVersion(strategy.CombineAll)
	versionReader := &strategyRunVersionReader{version: version}
	runReader := &strategyRunStageReader{set: RunStageSet{RunStatus: "succeeded"}}
	resultReader := &strategyRunResultReader{envelopes: []result.Envelope{
		newStrategyRunFactorEnvelope(t, testStrategySecurityID, testStrategyTradeDate, testStrategySystemAsOf, "0.08"),
	}}
	usecase, err := NewEvaluateStrategyForRun(versionReader, runReader, resultReader, newTestStrategyEvaluator(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := usecase.Execute(
		context.Background(), "run_123", version.StrategyRef, version.Number,
	); !errors.Is(err, ErrStrategyEvaluationInput) {
		t.Fatalf("missing Run SystemAsOf error = %v, want ErrStrategyEvaluationInput", err)
	}
	if resultReader.runRef != "" {
		t.Fatalf("Quant results were read without a frozen Run SystemAsOf: %q", resultReader.runRef)
	}
}

func TestEvaluateStrategyForRunReturnsNotEvaluableWhenOnlyRiskResultExists(t *testing.T) {
	version := testStrategyVersion(strategy.CombineAll)
	versionReader := &strategyRunVersionReader{version: version}
	resultReader := &strategyRunResultReader{envelopes: []result.Envelope{
		newStrategyRunRiskEnvelope(t, testStrategySecurityID, testStrategyTradeDate, testStrategySystemAsOf),
	}}
	usecase, err := NewEvaluateStrategyForRun(versionReader, newCompletedStrategyRunReader(), resultReader, newTestStrategyEvaluator(t))
	if err != nil {
		t.Fatal(err)
	}

	evaluation, err := usecase.Execute(context.Background(), "run_123", version.StrategyRef, version.Number)
	if err != nil {
		t.Fatalf("missing Indicator/Factor results should degrade to not_evaluable: %v", err)
	}
	if evaluation.Status != StrategyEvaluationNotEvaluable ||
		evaluation.SecurityID != testStrategySecurityID ||
		evaluation.TradeDate != testStrategyTradeDate ||
		evaluation.SystemAsOf != testStrategySystemAsOf ||
		len(evaluation.RuleResults) != 2 ||
		evaluation.RuleResults[0].Group != "entry" ||
		evaluation.RuleResults[0].Status != StrategyRuleNotEvaluable ||
		evaluation.RuleResults[0].Reason != "metric_missing" ||
		evaluation.RuleResults[1].Group != "exit" ||
		evaluation.RuleResults[1].Status != StrategyRuleNotEvaluable {
		t.Fatalf("strategy result did not retain identity and missing-metric reason: %+v", evaluation)
	}
}

func TestEvaluateStrategyForRunRejectsRunWithoutIndicatorOrFactorResults(t *testing.T) {
	version := testStrategyVersion(strategy.CombineAll)
	versionReader := &strategyRunVersionReader{version: version}
	resultReader := &strategyRunResultReader{}
	usecase, err := NewEvaluateStrategyForRun(versionReader, newCompletedStrategyRunReader(), resultReader, newTestStrategyEvaluator(t))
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
	usecase, err := NewEvaluateStrategyForRun(versionReader, newCompletedStrategyRunReader(), resultReader, newTestStrategyEvaluator(t))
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
	usecase, err := NewEvaluateStrategyForRun(versionReader, newCompletedStrategyRunReader(), &strategyRunResultReader{}, newTestStrategyEvaluator(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := usecase.Execute(context.Background(), "run_123", version.StrategyRef, version.Number); !errors.Is(err, ErrStrategyEvaluationInput) {
		t.Fatalf("wrong strategy version error = %v, want ErrStrategyEvaluationInput", err)
	}
}

func TestValidStrategyRunSystemAsOfAcceptsZeroOffsetLocation(t *testing.T) {
	value := strategyRunSystemAsOf().In(time.FixedZone("UTC+0", 0))
	if !validStrategyRunSystemAsOf(value) {
		t.Fatal("zero-offset Run cutoff must be accepted regardless of Location identity")
	}
}
