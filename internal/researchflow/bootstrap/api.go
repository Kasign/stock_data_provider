// Package bootstrap 的公开 API 层：把跨模块消费者需要的端口类型与错误哨兵
// 以 alias 方式暴露，避免 Server 直接 import Researchflow 内部 application/domain 包。
// 所有定义仍由内部包维护，本文件不复制任何权威类型或错误值，errors.Is 语义不变。
package bootstrap

import (
	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/domain"
	"example.com/stock-analysis-flow/internal/researchflow/execution"
	"example.com/stock-analysis-flow/internal/researchflow/parameterschema"
	"example.com/stock-analysis-flow/internal/researchflow/resourcepolicy"
	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

// 跨模块消费的端口类型别名。
type (
	RequestIdentity              = application.RequestIdentity
	DatabaseClock                = application.DatabaseClock
	IDGenerator                  = application.IDGenerator
	StageExecutor                = application.StageExecutor
	StageExecutionRequest        = application.StageExecutionRequest
	StageExecutionResult         = application.StageExecutionResult
	StageExecutorRegistration    = application.StageExecutorRegistration
	ResourcePolicyResolver       = application.ResourcePolicyResolver
	StageOutputExpectation       = application.StageOutputExpectation
	StageOutputResource          = application.StageOutputResource
	StageOutputAssociationReader = application.StageOutputAssociationReader

	CancelRunService = application.CancelRunService
	CreateRunService = application.CreateRunService
	GetRunService    = application.GetRunService

	OutboxMessage          = application.OutboxMessage
	OutboxStore            = application.OutboxStore
	OutboxPublisher        = application.OutboxPublisher
	OutboxDispatcher       = application.OutboxDispatcher
	OutboxDispatcherConfig = application.OutboxDispatcherConfig
	OutboxDispatchResult   = application.OutboxDispatchResult

	// HTTP 投影与结果读取使用的 domain 类型别名：JSON 形态完全不变，
	// Server 只换类型来源，不做 DTO 形态迁移。
	RunStatus        = domain.RunStatus
	StageStatus      = domain.StageStatus
	ResultSummary    = domain.ResultSummary
	Run              = domain.Run
	Stage            = domain.Stage
	CreateRunCommand = domain.CreateRunCommand

	CreateRunResult = application.CreateRunResult

	// 模板装配阶段的公开类型别名（Server 组合根持有但不构造规则）。
	Registry                    = stageoutput.Registry
	StageOutputRegistry         = stageoutput.Registry
	ParameterSchemaStore        = parameterschema.Validator
	ParameterSchemaValidator    = template.ParameterSchemaValidator
	ResourcePolicyStore         = resourcepolicy.Registry
	WorkflowTemplate            = template.WorkflowTemplate
	ApplicabilityEvaluator      = template.ApplicabilityEvaluator
	ResourcePolicySnapshot      = resourcepolicy.Snapshot
	StageOutputRegistryResolver = application.StageOutputRegistryResolver
	PolicyRegistry              = resourcepolicy.Registry
)

// Stage 成功态常量别名（结果与关联校验的成功判定使用）。
const (
	StageSucceeded = domain.StageSucceeded
	StageDegraded  = domain.StageDegraded
)

// 错误哨兵别名（值与内部包完全相同，errors.Is 可跨别名判断）。
var (
	ErrUnauthenticated            = application.ErrUnauthenticated
	ErrRunAccessDenied            = application.ErrRunAccessDenied
	ErrIdempotencyConflict        = application.ErrIdempotencyConflict
	ErrRunVersionConflict         = application.ErrRunVersionConflict
	ErrRunCancellationDenied      = application.ErrRunCancellationDenied
	ErrRunAlreadyTerminal         = application.ErrRunAlreadyTerminal
	ErrRunCancellationUnavailable = application.ErrRunCancellationUnavailable
	ErrStageOutputIntegrity       = application.ErrStageOutputIntegrity
	ErrInvalidCommand             = domain.ErrInvalidCommand
	ErrPolicyNotFound             = resourcepolicy.ErrPolicyNotFound
	ErrNoProviders                = resourcepolicy.ErrNoProviders
)

// 组合根公开构造入口（转发到权威实现）。
func NewStageOutputRegistrySet(registries ...*stageoutput.Registry) (*application.StageOutputRegistrySet, error) {
	interfaces := make([]application.StageOutputRegistry, 0, len(registries))
	for _, registry := range registries {
		interfaces = append(interfaces, registry)
	}
	return application.NewStageOutputRegistrySet(interfaces...)
}

func NewStageExecutorDispatcher(registrations ...StageExecutorRegistration) (StageExecutor, error) {
	return execution.NewStageExecutorDispatcher(registrations...)
}

func NewResourcePolicyRegistry() (*resourcepolicy.Registry, error) {
	return resourcepolicy.NewRegistry()
}

// ResourcePolicy 冻结 ref 常量别名。
const (
	NewsSearchConfiguredProvidersRef = resourcepolicy.NewsSearchConfiguredProvidersRef
	NewsFeedConfiguredSourcesRef     = resourcepolicy.NewsFeedConfiguredSourcesRef
	QuantDailyBarsProvidersRef       = resourcepolicy.QuantDailyBarsProvidersRef
)

// Stage Port 适配与 Registry 构建的公开入口（转发到 application 权威实现）。
func AdaptStagePortExecutor(next stageport.Executor) StageExecutor {
	return application.AdaptStagePortExecutor(next)
}

func ResourcePolicySnapshotToPort(snapshot resourcepolicy.Snapshot) stageport.ResourcePolicySnapshot {
	return application.ResourcePolicySnapshotToPort(snapshot)
}

func BuildStageOutputRegistry(descriptor stageport.OutputRegistryDescriptor) (*stageoutput.Registry, error) {
	return application.BuildStageOutputRegistry(descriptor)
}

// NewOutboxDispatcher 从公开 bootstrap 暴露 Outbox Dispatcher 构造入口。
func NewOutboxDispatcher(
	store OutboxStore,
	publisher OutboxPublisher,
	config OutboxDispatcherConfig,
) (*OutboxDispatcher, error) {
	return application.NewOutboxDispatcher(store, publisher, config)
}
