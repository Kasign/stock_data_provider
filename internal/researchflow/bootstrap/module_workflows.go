package bootstrap

import (
	"context"
	"errors"
	"fmt"

	newsstagecontract "example.com/stock-analysis-flow/internal/news/stagecontract"
	quantstagecontract "example.com/stock-analysis-flow/internal/quant/stagecontract"
	"example.com/stock-analysis-flow/internal/researchflow/application"
	"example.com/stock-analysis-flow/internal/researchflow/stageoutput"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
	"example.com/stock-analysis-flow/internal/researchflow/template"
)

// ModuleWorkflowSet is the complete Researchflow-owned publication set derived
// from business-module capability declarations.
type ModuleWorkflowSet struct {
	templates        []template.WorkflowTemplate
	outputRegistries application.StageOutputRegistryResolver
	parameterSchemas template.ParameterSchemaValidator
	applicability    template.ApplicabilityEvaluator
	resourcePolicies application.ResourcePolicyResolver
}

// WorkflowTemplateSummary 是对外暴露的模板身份元数据。
//
// CompleteReport 是「本模板需要 RunResult projector」的唯一判定结果，由 Bootstrap
// 从 template.OutputKind 归一化后给出。消费者（Server 组合根）不得自行比较
// output_kind 字符串：模板内部包不属于跨模块公开面，字符串比较会让门禁形同虚设，
// 也会在 OutputKind 归一化规则变化时出现两处判断漂移。
type WorkflowTemplateSummary struct {
	Ref                       string
	OutputKind                string
	CompleteReport            bool
	OutputRegistryFingerprint string
	ResourcePolicyRef         string
}

// TemplateSummaries returns diagnostic identity metadata without exposing template definitions.
func (s *ModuleWorkflowSet) TemplateSummaries() []WorkflowTemplateSummary {
	if s == nil {
		return nil
	}
	summaries := make([]WorkflowTemplateSummary, 0, len(s.templates))
	for _, workflowTemplate := range s.templates {
		outputKind := workflowTemplate.ResolvedOutputKind()
		summaries = append(summaries, WorkflowTemplateSummary{
			Ref:                       workflowTemplate.Ref,
			OutputKind:                outputKind,
			CompleteReport:            outputKind == template.OutputKindCompleteReport,
			OutputRegistryFingerprint: workflowTemplate.OutputRegistryFingerprint,
			ResourcePolicyRef:         workflowTemplate.ResourcePolicyRef,
		})
	}
	return summaries
}

// RequiresCompleteReportProjector reports whether any assembled template
// declares output_kind=complete_report. Such a template can only be served by a
// composition root that also assembles the RunResult projector.
func (s *ModuleWorkflowSet) RequiresCompleteReportProjector() bool {
	if s == nil {
		return false
	}
	for _, workflowTemplate := range s.templates {
		if workflowTemplate.ResolvedOutputKind() == template.OutputKindCompleteReport {
			return true
		}
	}
	return false
}

// publish persists module-owned templates through the private Bootstrap publisher.
// The concrete WorkflowTemplate type never crosses the Researchflow Bootstrap boundary.
func (s *ModuleWorkflowSet) publish(ctx context.Context, publisher templatePublisher) error {
	if s == nil || ctx == nil || publisher == nil || len(s.templates) == 0 {
		return errors.New("Researchflow module workflow set is unavailable for publication")
	}
	for _, workflowTemplate := range s.templates {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := publisher.Publish(ctx, workflowTemplate); err != nil {
			return fmt.Errorf("publish Researchflow workflow template %q: %w", workflowTemplate.Ref, err)
		}
	}
	return nil
}

// BuildModuleWorkflowSet constructs the complete News/Quant workflow template
// set and immutable Output Registry set from module-owned declarations.
// Server supplies only declarations and an opaque Researchflow ModuleResourcePolicies handle.
// BuildModuleWorkflowSet 把 News、Quant 等模块“声明自己能做什么”的信息，组装成用户可选择的分析模板。
// 业务模块负责提供 Stage 执行器和输出格式；Researchflow 负责组合模板、依赖和参数规则。
// 这样 Server 不必再复制一份 News/Quant 的业务流程定义。
func BuildModuleWorkflowSet(
	declarations []stageport.ModuleCapabilities,
	policies *ModuleResourcePolicies,
) (*ModuleWorkflowSet, error) {
	if policies == nil || policies.registry == nil || policies.resolver == nil {
		return nil, errors.New("Researchflow module workflow construction requires ResourcePolicy Registry")
	}
	if len(declarations) == 0 {
		return nil, errors.New("Researchflow module workflow declarations are empty")
	}
	// 先检查各模块的能力声明是否完整，例如 Stage 是否重复、是否有执行器、输出 Schema 是否齐全。
	// 声明不完整时在服务启动阶段就报错，不要等用户创建 Run 后才发现某一步根本无法执行。
	if err := validateModuleDeclarations(declarations); err != nil {
		return nil, fmt.Errorf("validate module workflow declarations: %w", err)
	}
	policyRegistry := policies.registry
	outputs, err := buildModuleOutputRegistries(declarations...)
	if err != nil {
		return nil, fmt.Errorf("build module Output Registries for workflow templates: %w", err)
	}
	schemas, err := newParameterSchemaValidator()
	if err != nil {
		return nil, fmt.Errorf("create Researchflow parameter Schema Validator: %w", err)
	}
	applicability := researchflowApplicabilityEvaluator{}
	templates := make([]template.WorkflowTemplate, 0, 7)
	registries := outputs.all()

	// News 模块没有被装配时，就不生成 News 模板；不能凭空造一个空的新闻步骤。
	newsDeclaration, hasNews := moduleDeclaration(declarations, "news")
	newsPrepareDeclared := false
	if hasNews {
		newsRegistry, ok := outputs.forStage(newsstagecontract.SearchCandidatesStageCode)
		if !ok {
			return nil, errors.New("News capabilities have no Search Candidates Output Registry")
		}
		hasFeed := hasDeclaredStage(newsDeclaration, newsstagecontract.CollectFeedsStageCode)
		newsPrepareDeclared = hasDeclaredStage(newsDeclaration, newsstagecontract.PrepareEvidenceStageCode)
		searchFingerprint, feedFingerprint := newsRegistry.Fingerprint(), ""
		if hasFeed {
			searchFingerprint, feedFingerprint = "", newsRegistry.Fingerprint()
		}
		searchTemplate, buildErr := buildNewsSearchWorkflowTemplate(
			newsRegistry, policyRegistry, schemas, applicability, searchFingerprint, feedFingerprint,
		)
		if buildErr != nil {
			return nil, fmt.Errorf("preflight News Search workflow template: %w", buildErr)
		}
		templates = append(templates, searchTemplate)
		if hasFeed {
			sourceRefs, inventoryOK := resourceInventory(newsDeclaration, stageport.NewsFeedConfiguredSourcesRef, stageport.ResourceInventorySourceEndpointRefs)
			if !inventoryOK || len(sourceRefs) == 0 {
				return nil, errors.New("News Feed Stage is declared without a configured Source/Endpoint inventory")
			}
			feedTemplate, feedErr := buildNewsFeedWorkflowTemplate(
				newsRegistry, policyRegistry, schemas, applicability, sourceRefs,
			)
			if feedErr != nil {
				return nil, fmt.Errorf("preflight News Feed workflow template: %w", feedErr)
			}
			templates = append(templates, feedTemplate)
		}
	}

	// Quant 模块的 Stage 独立注册：SMA20、Factor、Trend、Risk 可以各自执行。
	// 如果其中某个能力没有声明，就不生成对应的单项模板。
	quantDeclaration, hasQuant := moduleDeclaration(declarations, "quant")
	if hasQuant {
		providerCodes, ok := resourceInventory(quantDeclaration, stageport.QuantDailyBarsProvidersRef, stageport.ResourceInventoryProviderCodes)
		if !ok || len(providerCodes) == 0 {
			return nil, errors.New("Quant Stages are declared without a configured DailyBars Provider inventory")
		}
		quantEntries := make(map[string]stageport.OutputEntry, 6)
		quantDescriptors := make(map[string]stageport.OutputRegistryDescriptor, 6)
		for _, descriptor := range quantDeclaration.OutputRegistries {
			for _, entry := range descriptor.Entries {
				quantEntries[entry.StageCode] = entry
				quantDescriptors[entry.StageCode] = stageport.OutputRegistryDescriptor{
					Entries: []stageport.OutputEntry{entry},
				}
			}
		}
		buildQuantTemplate := func(stageCode string, build func(*stageOutputRegistry, quantStageTemplateIdentity) (template.WorkflowTemplate, error)) error {
			entry, exists := quantEntries[stageCode]
			if !exists {
				return nil
			}
			registry, found := outputs.forStage(stageCode)
			if !found {
				return fmt.Errorf("Quant Stage %q has no Output Registry", stageCode)
			}
			identity := quantStageTemplateIdentity{
				RegistryFingerprint: registry.Fingerprint(), StageCode: entry.StageCode,
				OutputType: entry.OutputType, SchemaVersion: entry.SchemaVersion,
				PayloadSchemaRef: entry.PayloadSchemaRef, QualitySummarySchemaRef: entry.QualitySummarySchemaRef,
				ProviderCodes: append([]string(nil), providerCodes...),
			}
			value, buildErr := build(registry, identity)
			if buildErr != nil {
				return fmt.Errorf("preflight Quant Stage %s workflow template: %w", stageCode, buildErr)
			}
			templates = append(templates, value)
			return nil
		}
		if err := buildQuantTemplate(quantstagecontract.SMA20StageCode, func(r *stageOutputRegistry, id quantStageTemplateIdentity) (template.WorkflowTemplate, error) {
			return buildQuantSMA20WorkflowTemplate(r, policyRegistry, schemas, applicability, id)
		}); err != nil {
			return nil, err
		}
		if err := buildQuantTemplate(quantstagecontract.FactorStageCode, func(r *stageOutputRegistry, id quantStageTemplateIdentity) (template.WorkflowTemplate, error) {
			return buildQuantFactorWorkflowTemplate(r, policyRegistry, schemas, applicability, id)
		}); err != nil {
			return nil, err
		}
		if err := buildQuantTemplate(quantstagecontract.FactorResearchStageCode, func(r *stageOutputRegistry, id quantStageTemplateIdentity) (template.WorkflowTemplate, error) {
			return buildQuantFactorResearchWorkflowTemplate(r, policyRegistry, schemas, id)
		}); err != nil {
			return nil, err
		}
		if err := buildQuantTemplate(quantstagecontract.FactorResearchSeriesStageCode, func(r *stageOutputRegistry, id quantStageTemplateIdentity) (template.WorkflowTemplate, error) {
			return buildQuantFactorResearchSeriesWorkflowTemplate(r, policyRegistry, schemas, id)
		}); err != nil {
			return nil, err
		}
		if err := buildQuantTemplate(quantstagecontract.TrendStageCode, func(r *stageOutputRegistry, id quantStageTemplateIdentity) (template.WorkflowTemplate, error) {
			return buildQuantTrendWorkflowTemplate(r, policyRegistry, schemas, applicability, id)
		}); err != nil {
			return nil, err
		}
		if err := buildQuantTemplate(quantstagecontract.RiskStageCode, func(r *stageOutputRegistry, id quantStageTemplateIdentity) (template.WorkflowTemplate, error) {
			return buildQuantRiskWorkflowTemplate(r, policyRegistry, schemas, applicability, id)
		}); err != nil {
			return nil, err
		}
		if err := buildQuantTemplate(quantstagecontract.DailyBacktestStageCode, func(r *stageOutputRegistry, id quantStageTemplateIdentity) (template.WorkflowTemplate, error) {
			return buildQuantBacktestWorkflowTemplate(r, policyRegistry, schemas, applicability, id)
		}); err != nil {
			return nil, err
		}

		requiredCodes := []string{
			quantstagecontract.SMA20StageCode, quantstagecontract.FactorStageCode,
			quantstagecontract.TrendStageCode, quantstagecontract.RiskStageCode,
			quantstagecontract.StrategyEvaluationStageCode,
		}
		allPresent := true
		for _, code := range requiredCodes {
			if _, ok := quantEntries[code]; !ok {
				allPresent = false
				break
			}
		}
		// 五个 Stage 都有真实输出契约时，才生成组合 Quant Research 模板；策略结果本身仍是普通 Stage Output。
		// 这不是要求四个 Stage 必须同时成功，而是要求部署确实具备这四种执行能力。
		if allPresent {
			orderedDescriptors := make([]stageport.OutputRegistryDescriptor, 0, len(requiredCodes))
			discriminators := make([][3]string, 0, len(requiredCodes))
			fingerprints := make([]string, 0, len(requiredCodes))
			for _, code := range requiredCodes {
				descriptor, ok := quantDescriptors[code]
				if !ok || len(descriptor.Entries) != 1 {
					return nil, fmt.Errorf("Quant combined workflow has invalid Output Registry descriptor for Stage %q", code)
				}
				entry := descriptor.Entries[0]
				registry, found := outputs.forStage(code)
				if !found {
					return nil, fmt.Errorf("Quant combined workflow has no Output Registry for Stage %q", code)
				}
				orderedDescriptors = append(orderedDescriptors, descriptor)
				discriminators = append(discriminators, [3]string{entry.StageCode, entry.OutputType, entry.SchemaVersion})
				fingerprints = append(fingerprints, registry.Fingerprint())
			}
			contract := quantResearchTemplateContract{
				SMAOutputRegistryFingerprint: fingerprints[0], FactorOutputRegistryFingerprint: fingerprints[1],
				TrendOutputRegistryFingerprint: fingerprints[2], RiskOutputRegistryFingerprint: fingerprints[3], StrategyOutputRegistryFingerprint: fingerprints[4],
				SMAStageCode: requiredCodes[0], FactorStageCode: requiredCodes[1],
				TrendStageCode: requiredCodes[2], RiskStageCode: requiredCodes[3], StrategyStageCode: requiredCodes[4],
				StageDescriptors: orderedDescriptors, StageDiscriminators: discriminators,
			}
			sma, _ := outputs.forStage(requiredCodes[0])
			factor, _ := outputs.forStage(requiredCodes[1])
			trend, _ := outputs.forStage(requiredCodes[2])
			risk, _ := outputs.forStage(requiredCodes[3])
			strategy, _ := outputs.forStage(requiredCodes[4])
			researchTemplate, combined, buildErr := buildQuantResearchWorkflowTemplate(sma, factor, trend, risk, strategy, policyRegistry, contract)
			if buildErr != nil {
				return nil, fmt.Errorf("preflight Quant Research workflow template: %w", buildErr)
			}
			templates = append(templates, researchTemplate)
			registries = append(registries, combined)

			// 完整研究报告还需要 News Prepare Evidence 能力。
			// 没有该能力时仍可提供 Quant 研究模板，但不能发布一个承诺生成完整报告的模板。
			if newsPrepareDeclared {
				prepareRegistry, found := outputs.forStage(newsstagecontract.PrepareEvidenceStageCode)
				if !found {
					return nil, errors.New("News Prepare Evidence capability has no Output Registry for report.research")
				}
				reportContract := contract
				// 完整报告目前只消费四种正式 Quant Result；策略评估是 Researchflow Stage Output，不混入报告的 Quant Result Registry。
				reportContract.StageDescriptors = append([]stageport.OutputRegistryDescriptor(nil), contract.StageDescriptors[:4]...)
				reportContract.StageDiscriminators = append([][3]string(nil), contract.StageDiscriminators[:4]...)
				reportTemplate, reportCombined, buildErr := buildReportResearchWorkflowTemplate(
					prepareRegistry,
					[4]*stageoutput.Registry{sma, factor, trend, risk},
					policyRegistry, reportContract,
				)
				if buildErr != nil {
					return nil, fmt.Errorf("preflight report.research workflow template: %w", buildErr)
				}
				templates = append(templates, reportTemplate)
				registries = append(registries, reportCombined)
			}
		}
	}

	// 汇总模块提供的输出注册表，并创建不可变 Registry 集合。
	// Registry 描述某个 Stage 的结果类型和 Schema，Worker 保存结果前会按它检查数据格式。
	registryPorts := make([]application.StageOutputRegistry, 0, len(registries))
	for _, registry := range registries {
		registryPorts = append(registryPorts, registry)
	}
	registrySet, err := application.NewStageOutputRegistrySet(registryPorts...)
	if err != nil {
		return nil, fmt.Errorf("build immutable module Output Registry set: %w", err)
	}
	if len(templates) == 0 {
		return nil, errors.New("module capability declarations produced no workflow templates")
	}
	return &ModuleWorkflowSet{
		templates:        append([]template.WorkflowTemplate(nil), templates...),
		outputRegistries: registrySet,
		parameterSchemas: schemas,
		applicability:    applicability,
		resourcePolicies: policies.resolver,
	}, nil
}

func moduleDeclaration(declarations []stageport.ModuleCapabilities, moduleCode string) (stageport.ModuleCapabilities, bool) {
	for _, declaration := range declarations {
		if declaration.ModuleCode == moduleCode {
			return declaration, true
		}
	}
	return stageport.ModuleCapabilities{}, false
}

func hasDeclaredStage(declaration stageport.ModuleCapabilities, stageCode string) bool {
	for _, capability := range declaration.Stages {
		if capability.Registration.StageCode == stageCode {
			return true
		}
	}
	return false
}

func resourceInventory(
	declaration stageport.ModuleCapabilities,
	policyRef string,
	kind stageport.ResourceInventoryKind,
) ([]string, bool) {
	for _, inventory := range declaration.ResourceInventories {
		if inventory.PolicyRef == policyRef && inventory.Kind == kind {
			return append([]string(nil), inventory.Values...), true
		}
	}
	return nil, false
}

// quantResearchCombinedOutputRegistryFingerprint is the next immutable combined
// Registry version. Existing frozen versions are never replaced in place.
const quantResearchCombinedOutputRegistryFingerprint = "1.10.0"
