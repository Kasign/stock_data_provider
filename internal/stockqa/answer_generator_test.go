package stockqa

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/llm"
)

func TestLLMQuestionAnswerGeneratorUsesNoToolsAndRecordsActualModel(t *testing.T) {
	provider := &questionInterpreterTestProvider{response: llm.ModelResponse{
		ProviderID: "test-provider", RequestID: "response-request",
		ResponseID: "response-1", Status: llm.ResponseCompleted,
		OutputText:     "市盈率是股价与每股收益的比值。",
		ModelRequested: "configured-model", ModelActual: "runtime-model",
		ModelVersion: "runtime-version",
	}}
	generator, err := NewLLMQuestionAnswerGenerator(
		provider, "test-provider", "configured-model", time.Second,
		llm.CapabilityState{
			ProviderID: "test-provider", ModelID: "configured-model",
			MaxOutputTokensLimit: 1024,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	plan := QuestionPlan{Domains: []DataDomain{DomainGeneral}}
	got, err := generator.Generate(context.Background(), "什么是市盈率？", QuestionDataResult{
		Prepared: PreparedQuestion{Status: PreparationReady, Plan: &plan},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Content != "市盈率是股价与每股收益的比值。" ||
		got.ModelActual != "runtime-model" || got.ModelVersion != "runtime-version" {
		t.Fatalf("回答或实际模型元数据不正确: %+v", got)
	}
	if provider.request.PurposeCode != questionAnswerPurpose ||
		provider.request.ToolChoice != "none" || len(provider.request.Tools) != 0 {
		t.Fatalf("回答请求必须使用独立用途且禁止工具调用: %+v", provider.request)
	}
	if provider.request.MaxOutputTokens != 1024 {
		t.Fatalf("输出 token 上限未遵循模型能力证据: %d", provider.request.MaxOutputTokens)
	}
}

func TestLLMQuestionAnswerGeneratorUsesFullDeclaredOutputLimit(t *testing.T) {
	provider := &questionInterpreterTestProvider{response: llm.ModelResponse{
		Status: llm.ResponseCompleted, OutputText: "完整回答",
	}}
	generator, err := NewLLMQuestionAnswerGenerator(
		provider, "test-provider", "test-model", time.Second,
		llm.CapabilityState{
			ProviderID: "test-provider", ModelID: "test-model",
			MaxOutputTokensLimit: 8192,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	plan := QuestionPlan{Domains: []DataDomain{DomainGeneral}}
	if _, err := generator.Generate(context.Background(), "请详细分析", QuestionDataResult{
		Prepared: PreparedQuestion{Status: PreparationReady, Plan: &plan},
	}); err != nil {
		t.Fatal(err)
	}
	if provider.request.MaxOutputTokens != 8192 {
		t.Fatalf("回答输出上限 = %d，期望使用模型声明的 8192 tokens", provider.request.MaxOutputTokens)
	}
}

func TestLLMQuestionAnswerGeneratorGeneralModeSupportsResearchTopics(t *testing.T) {
	provider := &questionInterpreterTestProvider{response: llm.ModelResponse{
		Status: llm.ResponseCompleted, OutputText: "可以从商业模式、盈利质量和估值假设进行比较。",
	}}
	generator, err := NewLLMQuestionAnswerGenerator(
		provider, "test-provider", "test-model", time.Second,
		llm.CapabilityState{
			ProviderID: "test-provider", ModelID: "test-model",
			MaxOutputTokensLimit: 2048,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	plan := QuestionPlan{Domains: []DataDomain{DomainGeneral}}
	_, err = generator.Generate(context.Background(), "比较两家公司的商业模式和估值逻辑", QuestionDataResult{
		Prepared: PreparedQuestion{Status: PreparationReady, Plan: &plan},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(provider.request.InputText, "general_knowledge") {
		t.Fatal("一般研究问题没有进入 general_knowledge 模式")
	}
	for _, phrase := range []string{
		"基本面分析框架",
		"估值逻辑",
		"新闻与公告背景",
		"多证券比较",
		"不要把回答范围限制为术语解释",
		"不要仅因问题包含多个方面就要求用户拆分",
		"不能把记忆或推测包装成最新事实",
	} {
		if !strings.Contains(provider.request.Instructions, phrase) {
			t.Fatalf("回答提示词缺少研究问题支持规则 %q", phrase)
		}
	}
}

func TestLLMQuestionAnswerGeneratorRejectsIncompleteOrEmptyResponse(t *testing.T) {
	tests := []struct {
		name     string
		response llm.ModelResponse
		err      error
	}{
		{
			name:     "incomplete",
			response: llm.ModelResponse{Status: llm.ResponseIncomplete, OutputText: "部分回答"},
		},
		{
			name: "tool call",
			response: llm.ModelResponse{
				Status:     llm.ResponseCompleted,
				ToolCalls:  []llm.ModelToolCall{{Name: "unexpected"}},
				OutputText: "回答",
			},
		},
		{
			name:     "empty",
			response: llm.ModelResponse{Status: llm.ResponseCompleted},
		},
		{
			name: "provider error",
			err:  errors.New("gateway unavailable"),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			provider := &questionInterpreterTestProvider{response: test.response, err: test.err}
			generator, err := NewLLMQuestionAnswerGenerator(
				provider, "test-provider", "test-model", time.Second,
				llm.CapabilityState{
					ProviderID: "test-provider", ModelID: "test-model",
					MaxOutputTokensLimit: 2048,
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			plan := QuestionPlan{Domains: []DataDomain{DomainGeneral}}
			if _, err := generator.Generate(context.Background(), "解释一个概念", QuestionDataResult{
				Prepared: PreparedQuestion{Status: PreparationReady, Plan: &plan},
			}); err == nil {
				t.Fatal("不完整、空响应或 Provider 错误不能作为成功回答")
			}
		})
	}
}

func TestLLMQuestionAnswerGeneratorRejectsProjectEvidenceForGeneralQuestion(t *testing.T) {
	provider := &questionInterpreterTestProvider{response: llm.ModelResponse{
		Status: llm.ResponseCompleted, OutputText: "回答",
	}}
	generator, err := NewLLMQuestionAnswerGenerator(
		provider, "test-provider", "test-model", time.Second,
		llm.CapabilityState{
			ProviderID: "test-provider", ModelID: "test-model",
			MaxOutputTokensLimit: 2048,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	plan := QuestionPlan{Domains: []DataDomain{DomainGeneral}}
	quote := &QuoteReadResult{Symbol: "sh600000"}
	if _, err := generator.Generate(context.Background(), "解释概念", QuestionDataResult{
		Prepared: PreparedQuestion{Status: PreparationReady, Plan: &plan},
		Quote:    quote,
	}); err == nil {
		t.Fatal("一般知识问题不能混入项目行情证据")
	}
	if provider.request.RequestID != "" {
		t.Fatal("证据不匹配时不应调用模型")
	}
}
