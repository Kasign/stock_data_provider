// Package contract 定义 News 对其他模块公开的契约聚合：配置 DTO 与诊断检查入口。
// 所有定义以 alias 转发到权威包，本包不复制定义。
package contract

import (
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newsdiagnostics "example.com/stock-analysis-flow/internal/news/diagnostics"
)

// 配置 DTO 与入口别名。
type (
	Config                           = newsconfig.Config
	FeedSource                       = newsconfig.FeedSource
	ProviderOutputPolicyRegistration = newsconfig.ProviderOutputPolicyRegistration
)

var Load = newsconfig.Load

// 配置环境变量常量别名。
const (
	BochaAPIKeyEnv               = newsconfig.BochaAPIKeyEnv
	BochaEndpointEnv             = newsconfig.BochaEndpointEnv
	EvidenceCursorActiveKeyIDEnv = newsconfig.EvidenceCursorActiveKeyIDEnv
	EvidenceCursorKeyRingEnv     = newsconfig.EvidenceCursorKeyRingEnv
	FeedSourcesEnv               = newsconfig.FeedSourcesEnv
	SearXNGEndpointEnv           = newsconfig.SearXNGEndpointEnv
	TavilyAPIKeyEnv              = newsconfig.TavilyAPIKeyEnv
	TavilyEndpointEnv            = newsconfig.TavilyEndpointEnv
)

// 诊断检查入口别名。
var (
	ParserChecks                = newsdiagnostics.ParserChecks
	ProviderConfigChecks        = newsdiagnostics.ProviderConfigChecks
	SourceCollectionPolicyCheck = newsdiagnostics.SourceCollectionPolicyCheck
	SourceEndpointCheck         = newsdiagnostics.SourceEndpointCheck
	StorageChecks               = newsdiagnostics.StorageChecks
	ObservationRetentionCheck   = newsdiagnostics.ObservationRetentionCheck
)

type (
	ObservationRetentionProbe = newsdiagnostics.ObservationRetentionProbe
	StorageProbe              = newsdiagnostics.StorageProbe
)
