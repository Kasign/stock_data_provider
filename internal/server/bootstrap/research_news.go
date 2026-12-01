package bootstrap

import (
	"database/sql"
	"errors"
	"fmt"

	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	researchnews "example.com/stock-analysis-flow/internal/research/adapters/news"
	researchapplication "example.com/stock-analysis-flow/internal/research/application"
	researchbootstrap "example.com/stock-analysis-flow/internal/research/bootstrap"
)

const researchflowCallerRef = "service:researchflow"

// researchNewsComposition 保存 News → Research 的真实模块内依赖。
// 它只在游标 Key Ring 已配置时创建；未配置时不生成默认密钥，也不开放分页查询。
type researchNewsComposition struct {
	query      *newsapp.EvidenceQueryFacade
	research   *researchapplication.Service
	importer   *researchnews.Importer
	authorizer *researchnews.Authorizer
}

// newResearchNewsComposition 在 Server 组合边界连接 News Bootstrap 提供的 PIT 查询、
// Research 消费方授权/导入 Adapter，以及 Research Bootstrap 提供的 Repository/Application Service。
func newResearchNewsComposition(db *sql.DB, newsRepository newsmodulebootstrap.Repository, cfg newsconfig.Config) (*researchNewsComposition, error) {
	if db == nil || newsRepository == nil {
		return nil, errors.New("News/Research composition requires the shared MariaDB resource and News Repository")
	}
	activeKeyID, keyRing, configured := cfg.EvidenceCursorKeyRing()
	if !configured {
		return nil, errors.New("News Evidence cursor Key Ring is not configured")
	}

	query, err := newsmodulebootstrap.NewResearchEvidenceQuery(newsRepository, activeKeyID, keyRing)
	if err != nil {
		return nil, fmt.Errorf("创建 News Evidence Query Facade 失败: %w", err)
	}

	repositories, err := researchbootstrap.NewRepositories(db)
	if err != nil {
		return nil, fmt.Errorf("创建 Research 模块 Repository 失败: %w", err)
	}
	authorizer, err := researchnews.NewAuthorizer(query)
	if err != nil {
		return nil, fmt.Errorf("创建 Research News Authorizer 失败: %w", err)
	}
	contextAuthorizer := &researchflowContextAuthorizer{
		callerRef: researchflowCallerRef, evidence: repositories.Evidence, evidenceAuthorizer: authorizer,
	}
	researchService, err := researchbootstrap.NewServiceWithClaims(repositories, authorizer, contextAuthorizer)
	if err != nil {
		return nil, fmt.Errorf("创建 Research Application Service 失败: %w", err)
	}
	importer, err := researchnews.NewImporter(query, researchService)
	if err != nil {
		return nil, fmt.Errorf("创建 Research News Evidence Importer 失败: %w", err)
	}
	return &researchNewsComposition{
		query: query, research: researchService, importer: importer, authorizer: authorizer,
	}, nil
}

