package reportprojector

import (
	"context"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/llm"
)

func TestBuildExplanationFailureCapturesSafeDiagnostics(t *testing.T) {
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	httpStatus := 504
	retryAfter := int64(5)
	response := llm.ModelResponse{
		Status: "failed", GatewayRequestID: "gateway-1", UpstreamRequestID: "upstream-1", DurationMS: 60001,
		Error: &llm.ModelErrorInfo{
			Kind: "timeout", StableCode: "upstream_timeout", Retryable: true,
			HTTPStatus: &httpStatus, RetryAfterSeconds: &retryAfter, SafeMessage: "模型上游请求超时",
		},
	}
	failure := buildExplanationFailure(ctx, "model_generate_failed", "provider-a", "model-a", "request-1",
		60*time.Second, time.Now().Add(-time.Minute), response)
	if failure.ReasonCode != "model_request_timeout" || failure.ContextStatus != "deadline_exceeded" ||
		failure.SafeMessage != "模型上游请求超时" || failure.ProviderID != "provider-a" ||
		failure.ModelID != "model-a" || failure.RequestID != "request-1" ||
		failure.GatewayRequestID != "gateway-1" || failure.UpstreamRequestID != "upstream-1" ||
		failure.ErrorCode != "upstream_timeout" || failure.HTTPStatus == nil || *failure.HTTPStatus != 504 ||
		failure.Retryable == nil || !*failure.Retryable || failure.RetryAfterSeconds == nil || *failure.RetryAfterSeconds != 5 ||
		failure.DurationMS != 60001 || failure.TimeoutBudgetMS != 60000 {
		t.Fatalf("LLM failure diagnostics were not captured safely: %+v", failure)
	}
}
