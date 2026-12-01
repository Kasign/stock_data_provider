package contract

import (
	"testing"

	researchnews "example.com/stock-analysis-flow/internal/research/adapters/news"
)

func TestConstructorAliasesMatchAuthority(t *testing.T) {
	if NewAuthorizer == nil || NewImporter == nil {
		t.Fatal("constructor aliases must be non-nil")
	}
	// 类型别名等价性由编译期赋值保证。
	var a *Authorizer
	var _ *researchnews.Authorizer = a
	var i *Importer
	var _ *researchnews.Importer = i
}
