// Command llm-gateway-check performs one real, non-streaming Responses call
// against the operator-configured LLM Gateway and reports whether the response
// carries the identity fields required by the complete-report projection.
//
// It deliberately never prints credentials, raw response bodies or endpoint
// URLs. The caller must configure SERVER_LLM_PROVIDER_JSON and
// SERVER_LLM_CAPABILITY_JSON plus the referenced secret before running it.
// No database or Redis connection is opened: this is an isolated Gateway probe.
//
// The probe semantics live in internal/server/llmtransport so the Owner Session
// endpoint and this CLI share exactly one implementation.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"example.com/stock-analysis-flow/internal/llm"
	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
	platformhttpclient "example.com/stock-analysis-flow/internal/platform/httpclient"
	serverconfig "example.com/stock-analysis-flow/internal/server/config"
	"example.com/stock-analysis-flow/internal/server/llmtransport"
	serverresources "example.com/stock-analysis-flow/internal/server/resources"
)

func run() int {
	if err := platformconfig.LoadDotEnvIfExists(".env"); err != nil {
		fmt.Fprintln(os.Stderr, "llm-gateway-check: load .env:", err)
		return 1
	}
	env := platformconfig.NewEnv()
	cfg, err := serverconfig.LoadLLM(env)
	if err != nil {
		fmt.Fprintln(os.Stderr, "llm-gateway-check: invalid LLM configuration:", err)
		return 1
	}
	if !cfg.Configured {
		fmt.Fprintln(os.Stderr, "llm-gateway-check:", llmtransport.ProbeReasonConfigMissing,
			"— set SERVER_LLM_PROVIDER_JSON and SERVER_LLM_CAPABILITY_JSON plus the referenced secret")
		return 1
	}

	client, err := platformhttpclient.New(platformhttpclient.Config{
		Timeout: time.Duration(cfg.Provider.RequestTimeoutMS) * time.Millisecond,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "llm-gateway-check: construct Platform HTTP client:", err)
		return 1
	}
	resources := &serverresources.Resources{HTTPClient: client}
	defer resources.Close()

	adapter, err := llmtransport.NewResponsesAdapter(
		resources, cfg.Provider, cfg.APIKey, cfg.Capabilities, llm.SystemClock{}, cfg.Policy,
	)
	if err != nil {
		fmt.Fprintln(os.Stderr, "llm-gateway-check: construct Gateway adapter:", err)
		return 1
	}
	now := time.Now().UTC()
	request, err := llmtransport.BuildProbeRequest(cfg.Provider, cfg.Capabilities, now)
	if err != nil {
		fmt.Fprintln(os.Stderr, "llm-gateway-check: build probe request:", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(cfg.Provider.RequestTimeoutMS)*time.Millisecond)
	defer cancel()
	response, callErr := adapter.Generate(ctx, request)
	report := llmtransport.EvaluateProbe(response, callErr)

	fmt.Printf("pass=%t status=%s model_requested=%s model_actual=%s model_version=%s response_id=%s gateway_request_id=%s output_chars=%d reason=%s\n",
		report.Pass, report.Status, report.ModelRequested, report.ModelActual,
		report.ModelVersion, report.ResponseID, report.GatewayRequestID,
		report.OutputChars, report.Reason)
	if report.Pass {
		fmt.Println("LLM 网关真实验收通过：响应身份字段完整，可用于完整报告的非权威解释投影。")
		return 0
	}
	fmt.Fprintln(os.Stderr, "LLM 网关真实验收未通过：响应缺失完整身份字段或调用失败；不会生成空壳报告。")
	return 1
}

func main() {
	os.Exit(run())
}
