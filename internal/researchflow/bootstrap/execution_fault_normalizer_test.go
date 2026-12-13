package bootstrap

import (
	"context"
	"errors"
	"strings"
	"testing"

	platformfault "example.com/stock-analysis-flow/internal/platform/fault"
)

type executionFaultIDGeneratorFake struct {
	ref string
	err error
}

func (f executionFaultIDGeneratorFake) NewRef(_ context.Context, kind string) (string, error) {
	if kind != "fault" {
		return "", errors.New("unexpected reference kind")
	}
	return f.ref, f.err
}

func TestExecutionFaultNormalizerProjectsSafePlatformFault(t *testing.T) {
	cause := platformfault.New(platformfault.ClassUnavailable, "news.provider.unavailable",
		"新闻服务暂时不可用", errors.New("secret token must not be exposed"))
	cause.Dependency = "news.provider.tavily"
	cause.Retryable = true

	normalizer, err := newExecutionFaultNormalizer(executionFaultIDGeneratorFake{ref: "fault_test_1"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := normalizer.NormalizeExecutionError(context.Background(), cause)
	if err != nil {
		t.Fatal(err)
	}
	if got.FaultRef != "fault_test_1" || got.ReasonCode != "provider_unavailable" ||
		got.Class != "unavailable" || got.Code != "news.provider.unavailable" ||
		got.SafeMessage != "新闻服务暂时不可用" || got.Dependency != "news.provider.tavily" || !got.Retryable {
		t.Fatalf("unexpected normalized Fault: %+v", got)
	}
}

func TestExecutionFaultNormalizerHidesUnstructuredErrorText(t *testing.T) {
	normalizer, err := newExecutionFaultNormalizer(executionFaultIDGeneratorFake{ref: "fault_test_2"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := normalizer.NormalizeExecutionError(context.Background(), errors.New("secret token=abc"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Class != "internal" || got.Code != "researchflow.stage.execution_failed" ||
		got.ReasonCode != "stage_execution_failed" || strings.Contains(got.SafeMessage, "secret token") {
		t.Fatalf("unstructured error was not safely projected: %+v", got)
	}
}

func TestExecutionFaultNormalizerDoesNotPromoteNonRetryableFault(t *testing.T) {
	cause := platformfault.New(platformfault.ClassUnavailable, "news.provider.unavailable",
		"新闻服务暂时不可用", nil)
	normalizer, err := newExecutionFaultNormalizer(executionFaultIDGeneratorFake{ref: "fault_test_3"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := normalizer.NormalizeExecutionError(context.Background(), cause)
	if err != nil {
		t.Fatal(err)
	}
	if got.ReasonCode != "stage_dependency_unavailable" || got.Retryable {
		t.Fatalf("non-retryable Fault was incorrectly mapped to retryable reason: %+v", got)
	}
}

func TestExecutionFaultNormalizerRejectsInvalidInputsAndIDs(t *testing.T) {
	if _, err := newExecutionFaultNormalizer(nil); err == nil {
		t.Fatal("nil ID generator must be rejected")
	}
	normalizer, err := newExecutionFaultNormalizer(executionFaultIDGeneratorFake{ref: " "})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := normalizer.NormalizeExecutionError(context.Background(), errors.New("failure")); err == nil {
		t.Fatal("empty generated FaultRef must be rejected")
	}
	if _, err := normalizer.NormalizeExecutionError(context.Background(), nil); err == nil {
		t.Fatal("nil execution error must be rejected")
	}
}
