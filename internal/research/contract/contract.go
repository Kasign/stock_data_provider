// Package contract 定义 Research 对其他模块公开的 News 授权适配契约。
// Evidence Importer 的组合入口归 Research Bootstrap，不暴露 Adapter 实现。
package contract

import researchnews "example.com/stock-analysis-flow/internal/research/adapters/news"

type Authorizer = researchnews.Authorizer

var NewAuthorizer = researchnews.NewAuthorizer
