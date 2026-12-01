// Package contract 定义 Research 对其他模块公开的 News 证据适配契约。
// 所有定义以 alias 转发到权威包，本包不复制定义。
package contract

import researchnews "example.com/stock-analysis-flow/internal/research/adapters/news"

type (
	Authorizer = researchnews.Authorizer
	Importer   = researchnews.Importer
)

var (
	NewAuthorizer = researchnews.NewAuthorizer
	NewImporter   = researchnews.NewImporter
)
