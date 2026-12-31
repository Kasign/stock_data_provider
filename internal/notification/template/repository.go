package template

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Repository 保存当前模板定义。相同内容可幂等写入；内容变化直接覆盖。
type Repository interface {
	Save(ctx context.Context, definition Definition) (digest string, duplicate bool, err error)
	Get(ctx context.Context, templateID string) (definition Definition, digest string, found bool, err error)
}

var (
	ErrRepositoryNotFound       = errors.New("notification: template repository record not found")
	ErrRepositoryUnavailable    = errors.New("notification: template repository is unavailable")
	ErrRepositoryDigestMismatch = errors.New("notification: template repository digest mismatch")
)

// LoadFromRepository 按当前模板定义装载到 Registry。
func (r *Registry) LoadFromRepository(ctx context.Context, repository Repository, templateID string) error {
	if r == nil {
		return ErrInvalidTemplateLimits
	}
	if ctx == nil || repository == nil || strings.TrimSpace(templateID) == "" {
		return ErrRepositoryUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	definition, storedDigest, found, err := repository.Get(ctx, templateID)
	if err != nil {
		return err
	}
	if !found {
		return ErrUnknownTemplate
	}
	if definition.TemplateID != templateID {
		return ErrRepositoryDigestMismatch
	}
	actualDigest, err := DefinitionDigest(definition)
	if err != nil {
		return err
	}
	if storedDigest == "" || actualDigest != storedDigest {
		return ErrRepositoryDigestMismatch
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	registeredDigest, err := r.Register(definition)
	if err != nil {
		return err
	}
	if registeredDigest != storedDigest {
		return ErrRepositoryDigestMismatch
	}
	return nil
}

// LoadIDsFromRepository 批量装载当前模板。所有记录校验和编译成功后才一次性写入 Registry，避免部分装载。
func (r *Registry) LoadIDsFromRepository(ctx context.Context, repository Repository, templateIDs []string) error {
	if r == nil {
		return ErrInvalidTemplateLimits
	}
	if ctx == nil || repository == nil || len(templateIDs) == 0 {
		return ErrRepositoryUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	type preparedTemplate struct {
		id       string
		compiled *compiledTemplate
		digest   string
	}
	prepared := make([]preparedTemplate, 0, len(templateIDs))
	seen := make(map[string]struct{}, len(templateIDs))
	for _, templateID := range templateIDs {
		if strings.TrimSpace(templateID) == "" {
			return ErrRepositoryUnavailable
		}
		if _, exists := seen[templateID]; exists {
			return fmt.Errorf("%w: duplicate template %s", ErrRepositoryDigestMismatch, templateID)
		}
		seen[templateID] = struct{}{}

		definition, storedDigest, found, err := repository.Get(ctx, templateID)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("%w: %s", ErrUnknownTemplate, templateID)
		}
		if definition.TemplateID != templateID {
			return ErrRepositoryDigestMismatch
		}
		digest, err := DefinitionDigest(definition)
		if err != nil {
			return err
		}
		if storedDigest == "" || digest != storedDigest {
			return ErrRepositoryDigestMismatch
		}
		if err := ValidateDefinition(definition, r.limits); err != nil {
			return err
		}
		compiled, err := compileDefinition(definition, digest)
		if err != nil {
			return err
		}
		prepared = append(prepared, preparedTemplate{id: templateID, compiled: compiled, digest: digest})
		if err := ctx.Err(); err != nil {
			return err
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	for _, item := range prepared {
		r.templates[item.id] = item.compiled
	}
	return nil
}
