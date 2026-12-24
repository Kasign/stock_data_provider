package stockqa

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	marketdataapp "example.com/stock-analysis-flow/internal/marketdata/app"
)

type fixedQuestionInterpreter struct {
	result QuestionInterpretation
	err    error
}

func (f fixedQuestionInterpreter) Interpret(context.Context, string) (QuestionInterpretation, error) {
	return f.result, f.err
}

func validSecuritySnapshot() marketdataapp.SecuritySearchSnapshot {
	return marketdataapp.SecuritySearchSnapshot{
		Total: 1, TotalIsExact: true, Source: "directory", QualityStatus: marketdataapp.QualityValid,
		Items: []marketdataapp.SecuritySearchItem{{
			Symbol: "600519.SH", Code: "600519", Name: "贵州茅台", Exchange: "SH",
		}},
	}
}

func TestPrepareQuestionBuildsBoundedDailyBarsPlan(t *testing.T) {
	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	interpreter := fixedQuestionInterpreter{result: QuestionInterpretation{
		Status: InterpretationReady, Intent: IntentDailyBars, SecurityQuery: "贵州茅台", TimeExpression: "近20天",
	}}
	got, err := PrepareQuestion(
		context.Background(), Question{Text: "贵州茅台最近表现如何？"}, interpreter,
		fakeSecuritySearch{snapshot: validSecuritySnapshot()}, fixedTimeSource{now: now},
	)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != PreparationReady || got.Plan == nil {
		t.Fatalf("PrepareQuestion() = %+v, want ready plan", got)
	}
	if len(got.Plan.Domains) != 1 || got.Plan.Domains[0] != DomainDailyBars {
		t.Fatalf("domains = %v, want only daily_bars", got.Plan.Domains)
	}
	if got.Plan.DailyBarsLimit != defaultDailyBarsLimit {
		t.Fatalf("daily bars limit = %d, want default %d", got.Plan.DailyBarsLimit, defaultDailyBarsLimit)
	}
	if got.Plan.Security == nil || got.Plan.Security.Symbol != "600519.SH" {
		t.Fatalf("security = %+v, want resolved 600519.SH", got.Plan.Security)
	}
	if got.SecurityResolution == nil || got.SecurityResolution.Status != SecurityResolved {
		t.Fatalf("security resolution = %+v, want retained resolved status", got.SecurityResolution)
	}
	if got.Plan.AnalysisTime.WindowFrom == nil || got.Plan.AnalysisTime.Mode != AnalysisTimeLookback {
		t.Fatalf("analysis time = %+v, want anchored lookback", got.Plan.AnalysisTime)
	}
}

func TestPrepareQuestionRetainsDegradedSecurityQuality(t *testing.T) {
	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	snapshot := validSecuritySnapshot()
	snapshot.QualityStatus = marketdataapp.QualityStale
	snapshot.QualityReasons = []string{"证券目录数据过期"}

	got, err := PrepareQuestion(
		context.Background(), Question{Text: "贵州茅台最近走势怎么样？"},
		fixedQuestionInterpreter{result: QuestionInterpretation{
			Status: InterpretationReady, Intent: IntentDailyBars, SecurityQuery: "贵州茅台",
		}},
		fakeSecuritySearch{snapshot: snapshot}, fixedTimeSource{now: now},
	)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != PreparationReady || got.Plan == nil || got.Plan.Security == nil {
		t.Fatalf("PrepareQuestion() = %+v, want usable plan with degraded directory result", got)
	}
	if got.SecurityResolution == nil || got.SecurityResolution.Status != SecurityDegraded {
		t.Fatalf("security resolution = %+v, want retained degraded status", got.SecurityResolution)
	}
	if len(got.SecurityResolution.QualityReasons) != 1 || got.SecurityResolution.QualityReasons[0] != "证券目录数据过期" {
		t.Fatalf("security quality reasons = %v, want original Data reason", got.SecurityResolution.QualityReasons)
	}
}

func TestPrepareQuestionPrioritizesCancellationOverInterpreterError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got, err := PrepareQuestion(ctx, Question{Text: "测试问题"}, cancelingErrorInterpreter{cancel: cancel}, nil, nil)
	if !errors.Is(err, context.Canceled) || got.Status != PreparationFailed {
		t.Fatalf("cancelled interpreter = %+v, %v; want context.Canceled", got, err)
	}
}

type cancelingErrorInterpreter struct {
	cancel context.CancelFunc
}

func (i cancelingErrorInterpreter) Interpret(context.Context, string) (QuestionInterpretation, error) {
	i.cancel()
	return QuestionInterpretation{}, errors.New("provider failed while cancelling")
}

func TestPrepareQuestionClarifiesWhenDegradedSearchHasNoUsableSecurity(t *testing.T) {
	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	got, err := PrepareQuestion(
		context.Background(), Question{Text: "某只冷门股票现在多少钱？"},
		fixedQuestionInterpreter{result: QuestionInterpretation{Status: InterpretationReady, Intent: IntentQuote, SecurityQuery: "某只冷门股票"}},
		fakeSecuritySearch{snapshot: marketdataapp.SecuritySearchSnapshot{
			Source: "provider", QualityStatus: marketdataapp.QualityUnknown,
		}},
		fixedTimeSource{now: now},
	)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != PreparationNeedsClarification || got.Plan != nil || got.SecurityResolution == nil || got.SecurityResolution.Status != SecurityDegraded {
		t.Fatalf("PrepareQuestion() = %+v; want clarification retaining degraded empty search", got)
	}
	if !strings.Contains(got.Message, "不能确认") {
		t.Fatalf("clarification message = %q; want explain uncertainty", got.Message)
	}
}

func TestPrepareQuestionDoesNotExposeSecurityProviderErrorToUser(t *testing.T) {
	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	got, err := PrepareQuestion(
		context.Background(), Question{Text: "贵州茅台现在多少钱？"},
		fixedQuestionInterpreter{result: QuestionInterpretation{
			Status: InterpretationReady, Intent: IntentQuote, SecurityQuery: "贵州茅台",
		}},
		fakeSecuritySearch{err: errors.New("provider internal endpoint timeout")},
		fixedTimeSource{now: now},
	)
	if err != nil || got.Status != PreparationFailed {
		t.Fatalf("PrepareQuestion() = %+v, %v; want failed result", got, err)
	}
	if strings.Contains(got.Message, "provider internal endpoint timeout") {
		t.Fatalf("user message leaked provider detail: %q", got.Message)
	}
	if got.SecurityResolution == nil || !strings.Contains(got.SecurityResolution.Reason, "provider internal endpoint timeout") {
		t.Fatalf("diagnostic reason was not retained: %+v", got.SecurityResolution)
	}
}

func TestPrepareQuestionReturnsClarificationForAmbiguousSecurity(t *testing.T) {
	snapshot := validSecuritySnapshot()
	snapshot.Total = 2
	snapshot.Items = append(snapshot.Items, marketdataapp.SecuritySearchItem{
		Symbol: "600000.SH", Code: "600000", Name: "浦发银行", Exchange: "SH",
	})
	got, err := PrepareQuestion(
		context.Background(), Question{Text: "银行最近行情怎么样？"},
		fixedQuestionInterpreter{result: QuestionInterpretation{Status: InterpretationReady, Intent: IntentQuote, SecurityQuery: "银行"}},
		fakeSecuritySearch{snapshot: snapshot}, fixedTimeSource{now: time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)},
	)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != PreparationNeedsClarification || got.Plan != nil || got.SecurityResolution == nil {
		t.Fatalf("PrepareQuestion() = %+v, want clarification with resolution", got)
	}
	if got.SecurityResolution.Status != SecurityAmbiguous || len(got.SecurityResolution.Candidates) != 2 {
		t.Fatalf("security resolution = %+v, want two candidates", got.SecurityResolution)
	}
}

func TestPrepareQuestionSupportsGeneralKnowledgeWithoutDataOrTimeDependencies(t *testing.T) {
	got, err := PrepareQuestion(
		context.Background(), Question{Text: "什么是市盈率？"},
		fixedQuestionInterpreter{result: QuestionInterpretation{Status: InterpretationReady, Intent: IntentGeneral}},
		nil, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != PreparationReady || got.Plan == nil || got.Plan.Domains[0] != DomainGeneral || got.Plan.Security != nil {
		t.Fatalf("PrepareQuestion() = %+v, want general-only plan", got)
	}
	if !got.Plan.AnalysisTime.SystemAsOf.IsZero() || !got.Plan.AnalysisTime.AsOf.IsZero() {
		t.Fatalf("general knowledge plan unexpectedly has market time: %+v", got.Plan.AnalysisTime)
	}
}

func TestPrepareQuestionSeparatesClarificationUnsupportedAndFailures(t *testing.T) {
	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	cases := []struct {
		name   string
		result QuestionInterpretation
		want   PreparationStatus
	}{
		{"interpreter clarification", QuestionInterpretation{Status: InterpretationNeedsClarification}, PreparationNeedsClarification},
		{"unsupported", QuestionInterpretation{Status: InterpretationUnsupported}, PreparationUnsupported},
		{"unknown intent", QuestionInterpretation{Status: InterpretationReady, Intent: "arbitrary"}, PreparationUnsupported},
		{"missing security", QuestionInterpretation{Status: InterpretationReady, Intent: IntentQuote}, PreparationNeedsClarification},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := PrepareQuestion(context.Background(), Question{Text: "测试问题"},
				fixedQuestionInterpreter{result: tc.result}, nil, fixedTimeSource{now: now})
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != tc.want {
				t.Fatalf("status = %q, want %q; result=%+v", got.Status, tc.want, got)
			}
		})
	}
	unknown, err := PrepareQuestion(context.Background(), Question{Text: "测试问题"},
		fixedQuestionInterpreter{result: QuestionInterpretation{Status: InterpretationReady, Intent: "model-internal-value"}},
		nil, fixedTimeSource{now: now})
	if err != nil || unknown.Status != PreparationUnsupported || unknown.Message != "当前暂不支持此类问股问题" {
		t.Fatalf("unknown intent result = %+v, %v; want fixed unsupported message", unknown, err)
	}
}

func TestPrepareQuestionRejectsUntrustedOrInconsistentInterpretation(t *testing.T) {
	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	cases := []struct {
		name   string
		result QuestionInterpretation
	}{
		{"general with security", QuestionInterpretation{Status: InterpretationReady, Intent: IntentGeneral, SecurityQuery: "贵州茅台"}},
		{"quote with daily limit", QuestionInterpretation{Status: InterpretationReady, Intent: IntentQuote, SecurityQuery: "贵州茅台", DailyBarsLimit: 10}},
		{"daily limit too large", QuestionInterpretation{Status: InterpretationReady, Intent: IntentDailyBars, SecurityQuery: "贵州茅台", DailyBarsLimit: 2001}},
		{"time expression too long", QuestionInterpretation{Status: InterpretationReady, Intent: IntentDailyBars, SecurityQuery: "贵州茅台", TimeExpression: strings.Repeat("日", 65)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := PrepareQuestion(context.Background(), Question{Text: "测试问题"},
				fixedQuestionInterpreter{result: tc.result}, fakeSecuritySearch{snapshot: validSecuritySnapshot()},
				fixedTimeSource{now: now})
			if err == nil || got.Status != PreparationFailed {
				t.Fatalf("PrepareQuestion() = %+v, %v; want failed", got, err)
			}
		})
	}
}

func TestPrepareQuestionSeparatesInvalidTimeFromTimeServiceFailure(t *testing.T) {
	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	base := QuestionInterpretation{Status: InterpretationReady, Intent: IntentQuote, SecurityQuery: "贵州茅台"}

	invalid := base
	invalid.TimeExpression = "下个月某天"
	got, err := PrepareQuestion(context.Background(), Question{Text: "贵州茅台下个月某天的行情"},
		fixedQuestionInterpreter{result: invalid}, fakeSecuritySearch{snapshot: validSecuritySnapshot()},
		fixedTimeSource{now: now})
	if err != nil || got.Status != PreparationNeedsClarification {
		t.Fatalf("invalid time result = %+v, %v; want clarification", got, err)
	}

	got, err = PrepareQuestion(context.Background(), Question{Text: "贵州茅台现在多少钱？"},
		fixedQuestionInterpreter{result: base}, fakeSecuritySearch{snapshot: validSecuritySnapshot()},
		failingTimeSource{})
	if err == nil || got.Status != PreparationFailed {
		t.Fatalf("time service failure = %+v, %v; want failed", got, err)
	}

	missingSecurity := QuestionInterpretation{Status: InterpretationReady, Intent: IntentQuote}
	got, err = PrepareQuestion(context.Background(), Question{Text: "现在行情怎么样？"},
		fixedQuestionInterpreter{result: missingSecurity}, nil, nil)
	if err != nil || got.Status != PreparationNeedsClarification {
		t.Fatalf("missing security without time service = %+v, %v; want clarification first", got, err)
	}
}

func TestPrepareQuestionClarifiesHistoricalQuoteInsteadOfFailing(t *testing.T) {
	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	for _, expression := range []string{"昨天", "近3天", "2026-12-17T12:00:00+08:00"} {
		t.Run(expression, func(t *testing.T) {
			got, err := PrepareQuestion(
				context.Background(), Question{Text: "贵州茅台 " + expression + " 行情"},
				fixedQuestionInterpreter{result: QuestionInterpretation{
					Status: InterpretationReady, Intent: IntentQuote,
					SecurityQuery: "贵州茅台", TimeExpression: expression,
				}},
				fakeSecuritySearch{snapshot: validSecuritySnapshot()}, fixedTimeSource{now: now},
			)
			if err != nil || got.Status != PreparationNeedsClarification || got.Plan != nil {
				t.Fatalf("historical Quote = %+v, %v; want clarification without internal error", got, err)
			}
		})
	}
}

func TestPrepareQuestionPreservesCancellationAfterSecuritySearch(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reader := cancelingSecuritySearch{cancel: cancel, snapshot: validSecuritySnapshot()}
	got, err := PrepareQuestion(
		ctx, Question{Text: "贵州茅台现在多少钱？"},
		fixedQuestionInterpreter{result: QuestionInterpretation{
			Status: InterpretationReady, Intent: IntentQuote, SecurityQuery: "贵州茅台",
		}},
		reader, fixedTimeSource{now: time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)},
	)
	if !errors.Is(err, context.Canceled) || got.Status != PreparationFailed {
		t.Fatalf("cancelled preparation = %+v, %v; want context cancellation", got, err)
	}
}

type cancelingSecuritySearch struct {
	cancel   context.CancelFunc
	snapshot marketdataapp.SecuritySearchSnapshot
}

func (s cancelingSecuritySearch) SearchStocks(context.Context, marketdataapp.SecuritySearchQuery) (marketdataapp.SecuritySearchSnapshot, error) {
	s.cancel()
	return s.snapshot, nil
}

func TestPrepareQuestionRetainsSecurityResolutionWhenTimePreparationFails(t *testing.T) {
	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	snapshot := validSecuritySnapshot()
	snapshot.QualityStatus = marketdataapp.QualityStale
	snapshot.QualityReasons = []string{"证券目录数据过期"}

	for _, tc := range []struct {
		name           string
		timeExpression string
		timeSource     TimeSource
		wantStatus     PreparationStatus
		wantErr        bool
	}{
		{"invalid expression", "下个月某天", fixedTimeSource{now: now}, PreparationNeedsClarification, false},
		{"time service failure", "", failingTimeSource{}, PreparationFailed, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := PrepareQuestion(
				context.Background(), Question{Text: "贵州茅台历史行情"},
				fixedQuestionInterpreter{result: QuestionInterpretation{
					Status: InterpretationReady, Intent: IntentDailyBars,
					SecurityQuery: "贵州茅台", TimeExpression: tc.timeExpression,
				}},
				fakeSecuritySearch{snapshot: snapshot}, tc.timeSource,
			)
			if got.Status != tc.wantStatus || (err != nil) != tc.wantErr {
				t.Fatalf("PrepareQuestion() = %+v, %v; want status %q, error=%v", got, err, tc.wantStatus, tc.wantErr)
			}
			if got.SecurityResolution == nil || got.SecurityResolution.Status != SecurityDegraded ||
				len(got.SecurityResolution.QualityReasons) != 1 ||
				got.SecurityResolution.QualityReasons[0] != "证券目录数据过期" {
				t.Fatalf("security resolution was lost: %+v", got.SecurityResolution)
			}
		})
	}
}

func TestPrepareQuestionPropagatesInterpreterAndDependencyFailures(t *testing.T) {
	now := time.Date(2026, 12, 18, 2, 30, 0, 0, time.UTC)
	_, err := PrepareQuestion(context.Background(), Question{Text: "测试"}, fixedQuestionInterpreter{err: errors.New("provider down")}, nil, fixedTimeSource{now: now})
	if err == nil {
		t.Fatal("interpreter failure unexpectedly accepted")
	}
	_, err = PrepareQuestion(context.Background(), Question{Text: "测试"}, nil, nil, fixedTimeSource{now: now})
	if err == nil {
		t.Fatal("missing interpreter unexpectedly accepted")
	}
	_, err = PrepareQuestion(
		context.Background(), Question{Text: "贵州茅台现在多少钱？"},
		fixedQuestionInterpreter{result: QuestionInterpretation{Status: InterpretationReady, Intent: IntentQuote, SecurityQuery: "贵州茅台"}},
		fakeSecuritySearch{snapshot: validSecuritySnapshot()}, nil,
	)
	if err == nil {
		t.Fatal("missing time source unexpectedly accepted for a market-data question")
	}
	_, err = PrepareQuestion(context.Background(), Question{Text: strings.Repeat("测", 4001)}, fixedQuestionInterpreter{}, nil, fixedTimeSource{now: now})
	if err == nil {
		t.Fatal("oversized question unexpectedly accepted")
	}
}

func TestPrepareQuestionRejectsDomainsWithoutAReadImplementation(t *testing.T) {
	for _, intent := range []QuestionIntent{"fundamentals", "valuations"} {
		got, err := PrepareQuestion(
			context.Background(), Question{Text: "分析这家公司的财务情况"},
			fixedQuestionInterpreter{result: QuestionInterpretation{
				Status: InterpretationReady, Intent: intent, SecurityQuery: "贵州茅台",
			}},
			nil, nil,
		)
		if err != nil {
			t.Fatalf("intent %q returned error: %v", intent, err)
		}
		if got.Status != PreparationUnsupported || got.Plan != nil {
			t.Fatalf("intent %q produced an unsupported ready plan: %+v", intent, got)
		}
	}
}

func TestPrepareQuestionClarificationDoesNotRequireSplittingCompoundQuestion(t *testing.T) {
	got, err := PrepareQuestion(
		context.Background(),
		Question{Text: "比较贵州茅台和五粮液的商业模式"},
		fixedQuestionInterpreter{result: QuestionInterpretation{Status: InterpretationNeedsClarification}},
		nil,
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != PreparationNeedsClarification {
		t.Fatalf("status = %q, want clarification", got.Status)
	}
	if strings.Contains(got.Message, "拆分成单一问题") ||
		strings.Contains(got.Message, "证券/公司名称") ||
		strings.Contains(got.Message, "时间范围") {
		t.Fatalf("clarification should not request unrelated securities, dates, or question splitting: %q", got.Message)
	}
}
