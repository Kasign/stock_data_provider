package bootstrap

// quantStageTemplateIdentity 聚合从 Quant 模块注入的冻结 Stage 输出身份。
// 字段值由 Server 组合根从 quantbootstrap 的权威常量填充；本模块只消费，
// 不复制、不硬编码其他模块的常量定义。
type quantStageTemplateIdentity struct {
	RegistryFingerprint         string
	StageCode               string
	OutputType              string
	SchemaVersion           string
	PayloadSchemaRef        string
	QualitySummarySchemaRef string
	ProviderCodes           []string
}
