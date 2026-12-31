package storage

import (
	"context"
	"database/sql"
	"errors"

	"example.com/stock-analysis-flow/internal/notification/application"
	"example.com/stock-analysis-flow/internal/notification/domain"
	"example.com/stock-analysis-flow/internal/notification/template"
)

// MySQLFanoutChannelConfigSelector 读取当前渠道配置。
// 当前配置若已停用，原样返回停用状态，调用方不得回退到其他渠道。
type MySQLFanoutChannelConfigSelector struct {
	db         *sql.DB
	repository application.ChannelConfigRepository
}

func NewMySQLFanoutChannelConfigSelector(db *sql.DB, repository application.ChannelConfigRepository) (*MySQLFanoutChannelConfigSelector, error) {
	if db == nil || repository == nil {
		return nil, application.ErrChannelConfigRepositoryUnavailable
	}
	return &MySQLFanoutChannelConfigSelector{db: db, repository: repository}, nil
}

func (s *MySQLFanoutChannelConfigSelector) ResolveForFanout(ctx context.Context, subscription domain.Subscription) (domain.ChannelConfigSnapshot, error) {
	if s == nil || s.db == nil || s.repository == nil || ctx == nil || subscription.ChannelRef == "" {
		return domain.ChannelConfigSnapshot{}, application.ErrChannelConfigRepositoryUnavailable
	}
	if err := ctx.Err(); err != nil {
		return domain.ChannelConfigSnapshot{}, err
	}
	return application.LoadChannelConfigSnapshot(ctx, s.repository, subscription.ChannelRef)
}

// MySQLFanoutTemplateSelector 确认当前模板存在且事件类型匹配。
type MySQLFanoutTemplateSelector struct {
	db         *sql.DB
	repository template.Repository
}

func NewMySQLFanoutTemplateSelector(db *sql.DB, repository template.Repository) (*MySQLFanoutTemplateSelector, error) {
	if db == nil || repository == nil {
		return nil, errors.New("notification storage: template selector requires database and repository")
	}
	return &MySQLFanoutTemplateSelector{db: db, repository: repository}, nil
}

func (s *MySQLFanoutTemplateSelector) ResolveForFanout(ctx context.Context, templateID, eventType string) error {
	if s == nil || s.db == nil || s.repository == nil || ctx == nil ||
		templateID == "" || eventType == "" {
		return template.ErrUnknownTemplate
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	definition, _, found, err := s.repository.Get(ctx, templateID)
	if err != nil {
		return err
	}
	if !found || definition.TemplateID != templateID || definition.EventType != eventType {
		return template.ErrUnknownTemplate
	}
	return nil
}

var _ application.FanoutChannelConfigSelector = (*MySQLFanoutChannelConfigSelector)(nil)
var _ application.FanoutTemplateSelector = (*MySQLFanoutTemplateSelector)(nil)
