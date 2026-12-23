package bootstrap

import (
	"errors"
	"fmt"
	"time"

	"example.com/stock-analysis-flow/internal/llm"
	serverconfig "example.com/stock-analysis-flow/internal/server/config"
	"example.com/stock-analysis-flow/internal/server/llmtransport"
	serverresources "example.com/stock-analysis-flow/internal/server/resources"
)

// serverLLMComposition 保存 Root Server 唯一创建的模型调用依赖。
// Researchflow 和 StockQA 共享 Provider 连接适配器，但各自使用独立的用途、提示词和请求参数。
type serverLLMComposition struct {
	provider        llm.Provider
	providerID      string
	modelID         string
	capabilities    llm.CapabilityState
	requestTimeout  time.Duration
}

// newServerLLMComposition 在 Server 组合根创建唯一的 LLM Provider。
// 未配置 LLM 时返回 nil，调用方应把它视为功能未配置，而不是自行补造默认模型或凭据。
func newServerLLMComposition(shared *serverresources.Resources, cfg serverconfig.LLM) (*serverLLMComposition, error) {
	if !cfg.Configured {
		return nil, nil
	}
	if shared == nil || shared.HTTPClient == nil {
		return nil, errors.New("共享 LLM Provider 需要 Server HTTP Client")
	}
	provider, err := llmtransport.NewResponsesAdapter(
		shared, cfg.Provider, cfg.APIKey, cfg.Capabilities, llm.SystemClock{}, cfg.Policy,
	)
	if err != nil {
		return nil, fmt.Errorf("创建 Responses Provider 失败: %w", err)
	}
	return &serverLLMComposition{
		provider: provider, providerID: cfg.Provider.ProviderID,
		modelID: cfg.Provider.DefaultModel, capabilities: cfg.Capabilities,
		requestTimeout: cfg.RequestTimeout,
	}, nil
}
