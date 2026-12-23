package bootstrap

import (
	"context"
	"errors"
	"testing"
	"time"

	marketdataapp "example.com/stock-analysis-flow/internal/marketdata/app"
	stockqaapp "example.com/stock-analysis-flow/internal/stockqa"
)

type stockQAQuestionInterpreterStub struct {
	result stockqaapp.QuestionInterpretation
	err    error
}

func (stub stockQAQuestionInterpreterStub) Interpret(context.Context, string) (stockqaapp.QuestionInterpretation, error) {
	return stub.result, stub.err
}

type stockQASecuritySearchStub struct {
	snapshot marketdataapp.SecuritySearchSnapshot
	err      error
	calls    int
}

func (stub *stockQASecuritySearchStub) SearchStocks(context.Context, marketdataapp.SecuritySearchQuery) (marketdataapp.SecuritySearchSnapshot, error) {
	stub.calls++
	return stub.snapshot, stub.err
}

type stockQATimeSourceStub struct {
	now   time.Time
	err   error
	calls int
}

func (stub *stockQATimeSourceStub) NowUTC(context.Context) (time.Time, error) {
	stub.calls++
	return stub.now, stub.err
}

func stockQAQuestionTestSecuritySnapshot() marketdataapp.SecuritySearchSnapshot {
	return marketdataapp.SecuritySearchSnapshot{
		Total: 1, TotalIsExact: true, Source: "test-directory",
		QualityStatus: marketdataapp.QualityValid,
		Items: []marketdataapp.SecuritySearchItem{{
			Symbol: "600519.SH", Code: "600519", Name: "贵州茅台", Exchange: "SH",
		}},
	}
}

func newStockQAQuestionPreparationComposition(
	interpretation stockqaapp.QuestionInterpretation,
	search *stockQASecuritySearchStub,
	clock *stockQATimeSourceStub,
) *ownerSessionComposition {
	return &ownerSessionComposition{
		questionInterpreter: stockQAQuestionInterpreterStub{result: interpretation},
		securitySearch:      search,
		timeSource:          clock,
	}
}

// 验证 Owner Session 使用现有 PrepareQuestion 完成解释、证券确认和服务端时间锚定。
func TestOwnerSessionPrepareQuestionBuildsProductionBoundedPlan(t *testing.T) {
	search := &stockQASecuritySearchStub{snapshot: stockQAQuestionTestSecuritySnapshot()}
	clock := &stockQATimeSourceStub{now: time.Date(2026, 12, 23, 2, 0, 0, 0, time.UTC)}
	composition := newStockQAQuestionPreparationComposition(
		stockqaapp.QuestionInterpretation{
			Status:        stockqaapp.InterpretationReady,
			Intent:        stockqaapp.IntentQuote,
			SecurityQuery: "贵州茅台",
		},
		search,
		clock,
	)

	got, err := composition.prepareQuestion(context.Background(), "贵州茅台现在多少钱？")
	if err != nil {
		t.Fatalf("prepareQuestion() error = %v", err)
	}
	if got.Status != stockqaapp.PreparationReady || got.Plan == nil {
		t.Fatalf("prepareQuestion() = %+v, want ready plan", got)
	}
	if got.Plan.Security == nil || got.Plan.Security.Symbol != "600519.SH" {
		t.Fatalf("resolved security = %+v, want Data-confirmed 600519.SH", got.Plan.Security)
	}
	if search.calls != 1 || clock.calls != 1 {
		t.Fatalf("dependency calls: search=%d clock=%d, want 1 each", search.calls, clock.calls)
	}
}

// 证券目录返回多个完整候选时，必须停在澄清阶段，不能生成可执行计划。
func TestOwnerSessionPrepareQuestionStopsOnAmbiguousSecurity(t *testing.T) {
	snapshot := stockQAQuestionTestSecuritySnapshot()
	snapshot.Total = 2
	snapshot.Items = append(snapshot.Items, marketdataapp.SecuritySearchItem{
		Symbol: "600000.SH", Code: "600000", Name: "浦发银行", Exchange: "SH",
	})
	search := &stockQASecuritySearchStub{snapshot: snapshot}
	clock := &stockQATimeSourceStub{now: time.Now().UTC()}
	composition := newStockQAQuestionPreparationComposition(
		stockqaapp.QuestionInterpretation{
			Status:        stockqaapp.InterpretationReady,
			Intent:        stockqaapp.IntentQuote,
			SecurityQuery: "银行",
		},
		search,
		clock,
	)

	got, err := composition.prepareQuestion(context.Background(), "银行现在多少钱？")
	if err != nil || got.Status != stockqaapp.PreparationNeedsClarification || got.Plan != nil {
		t.Fatalf("prepareQuestion() = %+v, %v; want clarification without plan", got, err)
	}
	if got.SecurityResolution == nil || got.SecurityResolution.Status != stockqaapp.SecurityAmbiguous {
		t.Fatalf("security resolution = %+v, want ambiguous", got.SecurityResolution)
	}
	if clock.calls != 0 {
		t.Fatalf("time source calls = %d, want 0 before security is resolved", clock.calls)
	}
}

// unsupported 问题不能触发 Data 搜索，避免模型把未开放的数据域带入读取链。
func TestOwnerSessionPrepareQuestionDoesNotSearchForUnsupportedIntent(t *testing.T) {
	search := &stockQASecuritySearchStub{snapshot: stockQAQuestionTestSecuritySnapshot()}
	clock := &stockQATimeSourceStub{now: time.Now().UTC()}
	composition := newStockQAQuestionPreparationComposition(
		stockqaapp.QuestionInterpretation{Status: stockqaapp.InterpretationUnsupported},
		search,
		clock,
	)

	got, err := composition.prepareQuestion(context.Background(), "分析这家公司未来估值")
	if err != nil || got.Status != stockqaapp.PreparationUnsupported {
		t.Fatalf("prepareQuestion() = %+v, %v; want unsupported", got, err)
	}
	if search.calls != 0 || clock.calls != 0 {
		t.Fatalf("unsupported question called dependencies: search=%d clock=%d", search.calls, clock.calls)
	}
}

func TestOwnerSessionPrepareQuestionReportsTimeSourceFailure(t *testing.T) {
	search := &stockQASecuritySearchStub{snapshot: stockQAQuestionTestSecuritySnapshot()}
	clockErr := errors.New("system clock unavailable")
	clock := &stockQATimeSourceStub{err: clockErr}
	composition := newStockQAQuestionPreparationComposition(
		stockqaapp.QuestionInterpretation{
			Status:        stockqaapp.InterpretationReady,
			Intent:        stockqaapp.IntentQuote,
			SecurityQuery: "贵州茅台",
		},
		search,
		clock,
	)

	got, err := composition.prepareQuestion(context.Background(), "贵州茅台现在多少钱？")
	if !errors.Is(err, clockErr) || got.Status != stockqaapp.PreparationFailed {
		t.Fatalf("prepareQuestion() = %+v, %v; want time-source failure", got, err)
	}
}

func TestOwnerSessionPrepareQuestionReportsMissingInterpreter(t *testing.T) {
	composition := &ownerSessionComposition{
		securitySearch: &stockQASecuritySearchStub{snapshot: stockQAQuestionTestSecuritySnapshot()},
		timeSource:     &stockQATimeSourceStub{now: time.Now().UTC()},
	}
	got, err := composition.prepareQuestion(context.Background(), "贵州茅台现在多少钱？")
	if err == nil || got.Status != stockqaapp.PreparationFailed {
		t.Fatalf("prepareQuestion() = %+v, %v; want explicit failed state", got, err)
	}
}

// 输入不合法时返回明确失败状态，且不得调用解释器、证券目录或时间服务。
func TestOwnerSessionPrepareQuestionRejectsInvalidInputWithoutCallingDependencies(t *testing.T) {
	search := &stockQASecuritySearchStub{snapshot: stockQAQuestionTestSecuritySnapshot()}
	clock := &stockQATimeSourceStub{now: time.Now().UTC()}
	composition := newStockQAQuestionPreparationComposition(
		stockqaapp.QuestionInterpretation{Status: stockqaapp.InterpretationReady, Intent: stockqaapp.IntentQuote, SecurityQuery: "贵州茅台"},
		search,
		clock,
	)

	got, err := composition.prepareQuestion(context.Background(), "   ")
	if err == nil || got.Status != stockqaapp.PreparationFailed || got.Plan != nil {
		t.Fatalf("prepareQuestion() = %+v, %v; want failed without plan", got, err)
	}
	if search.calls != 0 || clock.calls != 0 {
		t.Fatalf("invalid input called dependencies: search=%d clock=%d", search.calls, clock.calls)
	}
}
