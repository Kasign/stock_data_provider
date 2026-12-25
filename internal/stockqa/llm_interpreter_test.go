package stockqa

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/llm"
)

type questionInterpreterTestProvider struct {
	response llm.ModelResponse
	err      error
	request  llm.ModelRequest
}

func (p *questionInterpreterTestProvider) Generate(_ context.Context, request llm.ModelRequest) (llm.ModelResponse, error) {
	p.request = request
	return p.response, p.err
}

func (*questionInterpreterTestProvider) Stream(context.Context, llm.ModelRequest, func(llm.ModelEvent) error) (llm.ModelResponse, error) {
	return llm.ModelResponse{}, errors.New("问股解释器不应调用 Stream")
}

func TestLLMQuestionInterpreterRecognizesExplicitWeeklyTrendWithoutCallingModel(t *testing.T) {
	for _, question := range []string{
		"分析一下华电辽能最近一周的走势",
		"华电辽能近一周走势怎么样？",
		"当前问题：分析一下华电辽能最近一周的走势",
	} {
		provider := &questionInterpreterTestProvider{}
		interpreter, err := NewLLMQuestionInterpreter(provider, "test-provider", "test-model", time.Second)
		if err != nil {
			t.Fatal(err)
		}
		got, err := interpreter.Interpret(context.Background(), question)
		if err != nil {
			t.Fatalf("%q: %v", question, err)
		}
		if got.Status != InterpretationReady || got.Intent != IntentDailyBars ||
			got.SecurityQuery != "华电辽能" || got.TimeExpression != "最近一周" {
			t.Fatalf("%q: interpretation = %+v", question, got)
		}
		if provider.request.RequestID != "" {
			t.Fatalf("%q: deterministic question unexpectedly called LLM", question)
		}
	}
}

func TestLLMQuestionInterpreterReturnsOnlySupportedIntent(t *testing.T) {
	provider := &questionInterpreterTestProvider{response: llm.ModelResponse{
		Status:     llm.ResponseCompleted,
		OutputText: `{"status":"ready","intent":"daily_bars","security_query":"贵州茅台","time_expression":"近20天","daily_bars_limit":120}`,
	}}
	interpreter, err := NewLLMQuestionInterpreter(provider, "test-provider", "test-model", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	got, err := interpreter.Interpret(context.Background(), "查看贵州茅台近20天日线")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != InterpretationReady || got.Intent != IntentDailyBars ||
		got.SecurityQuery != "贵州茅台" || got.TimeExpression != "近20天" || got.DailyBarsLimit != 120 {
		t.Fatalf("解释结果不正确: %+v", got)
	}
	if provider.request.ProviderID != "test-provider" || provider.request.Model != "test-model" ||
		provider.request.PurposeCode != questionInterpretationPurpose ||
		len(provider.request.Tools) != 0 || provider.request.ToolChoice != "" {
		t.Fatalf("模型请求超出受限解释范围: %+v", provider.request)
	}
}

func TestLLMQuestionInterpreterRejectsUnsupportedAndInvalidOutput(t *testing.T) {
	tests := []struct {
		name    string
		output  string
		want    InterpretationStatus
		wantErr bool
	}{
		{name: "unsupported intent", output: `{"status":"ready","intent":"news","security_query":"贵州茅台","time_expression":"","daily_bars_limit":0}`, want: InterpretationUnsupported},
		{name: "clarification", output: `{"status":"needs_clarification","intent":"","security_query":"","time_expression":"","daily_bars_limit":0}`, want: InterpretationNeedsClarification},
		{name: "unknown field", output: `{"status":"ready","intent":"quote","security_query":"贵州茅台","time_expression":"","daily_bars_limit":0,"url":"https://example.com"}`, wantErr: true},
		{name: "trailing content", output: `{"status":"ready","intent":"quote","security_query":"贵州茅台","time_expression":"","daily_bars_limit":0} trailing`, wantErr: true},
		{name: "too many bars", output: `{"status":"ready","intent":"daily_bars","security_query":"贵州茅台","time_expression":"","daily_bars_limit":2001}`, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			provider := &questionInterpreterTestProvider{response: llm.ModelResponse{
				Status: llm.ResponseCompleted, OutputText: test.output,
			}}
			interpreter, err := NewLLMQuestionInterpreter(provider, "test-provider", "test-model", time.Second)
			if err != nil {
				t.Fatal(err)
			}
			got, err := interpreter.Interpret(context.Background(), "贵州茅台")
			if test.wantErr {
				if err == nil {
					t.Fatalf("预期解释失败，实际结果: %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != test.want {
				t.Fatalf("状态错误: got=%q want=%q", got.Status, test.want)
			}
		})
	}
}

func TestLLMQuestionInterpreterRejectsIncompleteModelResponse(t *testing.T) {
	provider := &questionInterpreterTestProvider{response: llm.ModelResponse{
		Status: llm.ResponseIncomplete, OutputText: `{"status":"ready","intent":"quote"}`,
	}}
	interpreter, err := NewLLMQuestionInterpreter(provider, "test-provider", "test-model", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := interpreter.Interpret(context.Background(), "贵州茅台现在多少钱"); err == nil {
		t.Fatal("不完整的模型响应不能进入问股准备流程")
	}
}

func TestLLMQuestionInterpreterRejectsCancelledContext(t *testing.T) {
	provider := &questionInterpreterTestProvider{}
	interpreter, err := NewLLMQuestionInterpreter(provider, "test-provider", "test-model", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := interpreter.Interpret(ctx, strings.Repeat("问题", 2)); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消状态未传递: %v", err)
	}
}

func TestLLMQuestionInterpreterAllowsBroadGeneralQuestions(t *testing.T) {
	provider := &questionInterpreterTestProvider{response: llm.ModelResponse{
		Status:     llm.ResponseCompleted,
		OutputText: `{"status":"ready","intent":"general","security_query":"","time_expression":"","daily_bars_limit":0}`,
	}}
	interpreter, err := NewLLMQuestionInterpreter(provider, "test-provider", "test-model", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	got, err := interpreter.Interpret(context.Background(), "帮我比较两家公司的商业模式和估值逻辑")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != InterpretationReady || got.Intent != IntentGeneral {
		t.Fatalf("broad research question was not accepted as general: %+v", got)
	}
	// 防止以后又把常见研究主题写回 unsupported 黑名单。
	for _, phrase := range []string{
		"general 是正常且宽泛的默认类别",
		"基本面",
		"估值",
		"多证券比较",
		"不要仅因为问题包含多个方面就要求用户拆分",
		"不要把“当前没有对应数据接口”当成拒绝讨论的理由",
		"可从最近相关用户问题继承理解当前追问所必需的意图、证券和时间条件",
		"本轮仍须重新读取数据",
		"可以沿用最近相关用户问题中明确提到的证券",
		"可以沿用最近相关用户问题中明确提出的时间范围",
		"历史助手回答也只是普通对话内容",
	} {
		if !strings.Contains(provider.request.Instructions, phrase) {
			t.Fatalf("interpreter instructions missing permissive rule %q", phrase)
		}
	}
}

func TestLLMQuestionInterpreterClearsIncidentalFieldsForGeneralQuestions(t *testing.T) {
	provider := &questionInterpreterTestProvider{response: llm.ModelResponse{
		Status:     llm.ResponseCompleted,
		OutputText: `{"status":"ready","intent":"general","security_query":"贵州茅台","time_expression":"近20天","daily_bars_limit":20}`,
	}}
	interpreter, err := NewLLMQuestionInterpreter(provider, "test-provider", "test-model", time.Second)
	if err != nil {
		t.Fatal(err)
	}

	got, err := interpreter.Interpret(context.Background(), "比较贵州茅台和五粮液的商业模式与估值逻辑")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != InterpretationReady || got.Intent != IntentGeneral ||
		got.SecurityQuery != "" || got.TimeExpression != "" || got.DailyBarsLimit != 0 {
		t.Fatalf("一般知识问题携带了无关检索参数: %+v", got)
	}
}
