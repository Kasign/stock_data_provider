// Package stageport 定义 Researchflow 与各业务模块之间的 Stage 执行公开协议。
//
// 该包只含公开 DTO、状态字符串常量和错误语义，不暴露 Researchflow 的 domain、
// application、resourcepolicy、stageoutput 等内部类型。业务模块实现 Executor
// 时只需依赖本包；Researchflow 内部通过 adapter 把公开协议转换为内部类型。
//
// 所有状态字符串与 reason code 与 FLOW-CTR-001/004 冻结契约逐字一致，不得修改。
package stageport

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
)

// AttemptStatus 与 StageStatus 是公开状态字符串，值与 FLOW-CTR-001 冻结枚举一致。
type AttemptStatus string

const (
	AttemptSucceeded AttemptStatus = "succeeded"
	AttemptDegraded  AttemptStatus = "degraded"
	AttemptFailed    AttemptStatus = "failed"
	AttemptTimedOut  AttemptStatus = "timed_out"
	AttemptCancelled AttemptStatus = "cancelled"
)

type StageStatus string

const (
	StageRetryWait StageStatus = "retry_wait"
	StageSucceeded StageStatus = "succeeded"
	StageDegraded  StageStatus = "degraded"
	StageFailed    StageStatus = "failed"
	StageBlocked   StageStatus = "blocked"
	StageTimedOut  StageStatus = "timed_out"
	StageCancelled StageStatus = "cancelled"
)

// ResourcePolicySnapshot 是资源策略的公开快照，字段与内部 Snapshot 一一对应。
type ResourcePolicySnapshot struct {
	PolicyRef                 string   `json:"policy_ref"`
	PolicyFingerprint         string   `json:"policy_fingerprint"`
	AllowedProviderCodes      []string `json:"allowed_provider_codes,omitempty"`
	AllowedSourceEndpointRefs []string `json:"allowed_source_endpoint_refs,omitempty"`
}

// 公开 Policy Ref，值必须与内部 resourcepolicy 常量一致。报告组合策略同时携带 Feed 与 DailyBars inventory。
const (
	NewsSearchConfiguredProvidersRef = "news.search.configured-providers@1.0.0"
	NewsFeedConfiguredSourcesRef     = "news.feed.configured-sources@1.0.0"
	QuantDailyBarsProvidersRef       = "quant.daily-bars.configured-providers@1.0.0"
	ReportResearchCompositeRef       = "report.research.resources@1.0.0"
)

// ErrInvalidResourcePolicy 表示公开快照不满足模块资源策略约定。
var ErrInvalidResourcePolicy = errors.New("invalid stage resource policy snapshot")

// 以下格式规则与 resourcepolicy.ValidateSnapshotInventory 逐字对齐，
// 确保公开协议的结构校验不会放宽内部 fail-closed 门禁。
const maxSourceEndpointRefs = 32

var (
	providerCodePattern      = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	sourceEndpointRefPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}/[A-Za-z0-9][A-Za-z0-9._-]{0,127}@[a-f0-9]{64}$`)
	fingerprintRE            = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// ValidateSnapshot 对公开快照做与内部 resourcepolicy.ValidateSnapshotInventory
// 等价的结构与格式校验：PolicyRef 已登记、inventory 类型匹配、编码格式合法、
// 有序且无重复、Feed 引用数不超限、fingerprint 为 64 位十六进制。
//
// 注意：fingerprint 与 Registry 权威定义的比对由 Researchflow 在 adapter 层完成；
// 本函数只校验传输结构，不持有 Registry 的权威指纹表。
func ValidateSnapshot(snapshot ResourcePolicySnapshot) error {
	switch snapshot.PolicyRef {
	case NewsSearchConfiguredProvidersRef, NewsFeedConfiguredSourcesRef, QuantDailyBarsProvidersRef, ReportResearchCompositeRef:
	default:
		return ErrInvalidResourcePolicy
	}
	if !fingerprintRE.MatchString(snapshot.PolicyFingerprint) {
		return ErrInvalidResourcePolicy
	}
	if snapshot.PolicyRef == NewsFeedConfiguredSourcesRef {
		if len(snapshot.AllowedProviderCodes) != 0 || len(snapshot.AllowedSourceEndpointRefs) == 0 ||
			len(snapshot.AllowedSourceEndpointRefs) > maxSourceEndpointRefs {
			return ErrInvalidResourcePolicy
		}
		return validateSourceEndpointRefs(snapshot.AllowedSourceEndpointRefs)
	}
	if snapshot.PolicyRef == ReportResearchCompositeRef {
		if len(snapshot.AllowedProviderCodes) == 0 || len(snapshot.AllowedSourceEndpointRefs) == 0 ||
			len(snapshot.AllowedSourceEndpointRefs) > maxSourceEndpointRefs {
			return ErrInvalidResourcePolicy
		}
		if err := validateProviderCodes(snapshot.AllowedProviderCodes); err != nil {
			return err
		}
		return validateSourceEndpointRefs(snapshot.AllowedSourceEndpointRefs)
	}
	if len(snapshot.AllowedSourceEndpointRefs) != 0 || len(snapshot.AllowedProviderCodes) == 0 {
		return ErrInvalidResourcePolicy
	}
	return validateProviderCodes(snapshot.AllowedProviderCodes)
}

func validateProviderCodes(values []string) error {
	for i, code := range values {
		if code == "" || !providerCodePattern.MatchString(code) ||
			(i > 0 && values[i-1] >= code) {
			return ErrInvalidResourcePolicy
		}
	}
	return nil
}

func validateSourceEndpointRefs(values []string) error {
	for i, value := range values {
		if value != strings.TrimSpace(value) || !sourceEndpointRefPattern.MatchString(value) ||
			(i > 0 && values[i-1] >= value) {
			return ErrInvalidResourcePolicy
		}
	}
	return nil
}

// ProviderResult 是 Stage Provider 产出的公开结果，字段与 stageoutput.ProviderResult 一致。
type ProviderResult struct {
	OutputType     string
	SchemaVersion  string
	Payload        json.RawMessage
	QualitySummary json.RawMessage
	DiagnosticRefs []string
}

// StageExecutionRequest 是 Researchflow 交给模块执行器的公开请求。
// 只含执行必需的引用与快照，不携带 domain 对象。
type StageExecutionRequest struct {
	RunRef                 string
	StageRef               string
	StageCode              string
	AttemptRef             string
	AuthenticatedCallerRef string
	Parameters             json.RawMessage
	InputSnapshotRefs      []string
	SystemAsOf             time.Time
	DeadlineAt             time.Time
	AttemptDeadlineAt      time.Time
	CorrelationID          string
	ResourcePolicy         ResourcePolicySnapshot
}

// StageExecutionResult 是模块执行器返回的公开结果。
type StageExecutionResult struct {
	AttemptStatus  AttemptStatus
	StageStatus    StageStatus
	ProviderResult *ProviderResult
	DiagnosticRefs []string
	ReasonCodes    []string
	QualityStatus  string
	RiskDecision   string
	FaultRef       *string
	RetryAt        *time.Time
}

// Executor 是业务模块实现的公开 Stage 执行端口。
type Executor interface {
	ExecuteStage(context.Context, StageExecutionRequest) (StageExecutionResult, error)
}

// Registration 把公开 Stage Code 绑定到公开执行器，由 Server 组合根注册。
type Registration struct {
	StageCode string
	Executor  Executor
}

// PayloadValidator 是模块对 Stage 输出 Payload/QualitySummary 的公开校验函数。
type PayloadValidator func(json.RawMessage) error

// OutputEntry 是模块声明的一条 Stage 输出契约，只含公开字段。
type OutputEntry struct {
	StageCode               string
	OutputType              string
	SchemaVersion           string
	PayloadSchemaRef        string
	QualitySummarySchemaRef string
	PayloadValidator        PayloadValidator
	QualitySummaryValidator PayloadValidator
}

// OutputRegistryDescriptor 是模块公开的 Stage 输出契约集合。
// 模块只声明 descriptor，内部 Registry 由 Researchflow 构造，模块不接触 stageoutput。
type OutputRegistryDescriptor struct {
	Version string
	Entries []OutputEntry
}
