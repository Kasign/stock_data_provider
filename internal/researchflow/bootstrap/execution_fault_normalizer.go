package bootstrap

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	platformfault "example.com/stock-analysis-flow/internal/platform/fault"
	"example.com/stock-analysis-flow/internal/researchflow/application"
)

type executionFaultNormalizer struct {
	ids IDGenerator
}

func newExecutionFaultNormalizer(ids IDGenerator) (application.ExecutionFaultNormalizer, error) {
	if ids == nil {
		return nil, errors.New("Researchflow execution fault normalizer requires an ID generator")
	}
	return executionFaultNormalizer{ids: ids}, nil
}

// NormalizeExecutionError stores only a safe diagnostic snapshot on the
// Attempt. The original error remains in server logs and is never returned
// through the Run Attempts API.
func (n executionFaultNormalizer) NormalizeExecutionError(ctx context.Context, cause error) (application.ExecutionFault, error) {
	if ctx == nil || cause == nil || n.ids == nil {
		return application.ExecutionFault{}, errors.New("Researchflow execution fault normalization inputs are invalid")
	}
	faultRef, err := n.ids.NewRef(ctx, "fault")
	if err != nil {
		return application.ExecutionFault{}, err
	}
	if strings.TrimSpace(faultRef) == "" {
		return application.ExecutionFault{}, errors.New("Researchflow fault ID generator returned an empty reference")
	}

	class := platformfault.ClassInternal
	code := "researchflow.stage.execution_failed"
	safeMessage := "Stage 执行失败，详细原因请查看服务端日志"
	dependency := ""
	retryable := false

	var platformFault *platformfault.Fault
	if errors.As(cause, &platformFault) && platformFault != nil && platformFault.Validate() == nil {
		class = platformFault.Class
		code = platformFault.Code
		safeMessage = platformFault.SafeMessage
		dependency = platformFault.Dependency
		retryable = platformFault.Retryable
	}

	reasonCode := executionFaultReasonCode(class, code, dependency, retryable)
	slog.Error("Researchflow Stage execution error normalized",
		"fault_ref", faultRef,
		"reason_code", reasonCode,
		"error", cause,
	)
	return application.ExecutionFault{
		FaultRef: faultRef, ReasonCode: reasonCode, Class: string(class),
		Code: code, SafeMessage: safeMessage, Dependency: dependency, Retryable: retryable,
	}, nil
}

func executionFaultReasonCode(class platformfault.Class, code, dependency string, retryable bool) string {
	providerDependency := strings.Contains(code, ".provider.") || strings.Contains(dependency, ".provider.") ||
		strings.HasPrefix(code, "provider.") || strings.HasPrefix(dependency, "provider.")
	switch class {
	case platformfault.ClassUnavailable:
		if providerDependency && retryable {
			return "provider_unavailable"
		}
		return "stage_dependency_unavailable"
	case platformfault.ClassTimeout:
		if providerDependency && retryable {
			return "provider_timeout"
		}
		return "stage_dependency_timeout"
	default:
		return "stage_execution_failed"
	}
}
