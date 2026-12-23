package bootstrap

import (
	"testing"

	serverconfig "example.com/stock-analysis-flow/internal/server/config"
	serverresources "example.com/stock-analysis-flow/internal/server/resources"
)

func TestNewServerLLMCompositionLeavesProviderUnconfigured(t *testing.T) {
	runtime, err := newServerLLMComposition(nil, serverconfig.LLM{})
	if err != nil {
		t.Fatalf("未配置 LLM 时不应装配失败: %v", err)
	}
	if runtime != nil {
		t.Fatal("未配置 LLM 时不应创建默认 Provider")
	}
}

func TestNewServerLLMCompositionRequiresSharedHTTPClient(t *testing.T) {
	_, err := newServerLLMComposition(&serverresources.Resources{}, serverconfig.LLM{Configured: true})
	if err == nil {
		t.Fatal("缺少共享 HTTP Client 时应拒绝创建 Provider")
	}
}
