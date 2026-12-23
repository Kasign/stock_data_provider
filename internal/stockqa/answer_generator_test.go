package stockqa

import (
	"context"
	"errors"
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
