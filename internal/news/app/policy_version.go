package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"example.com/stock-analysis-flow/internal/news/domain"
)

var ErrNewsPolicyStore = errors.New("news.policy.store_failed")

// NewsPolicyWriter 覆盖保存指定策略引用的当前定义。
type NewsPolicyWriter interface {
	SaveNewsPolicy(context.Context, domain.NewsPolicyRecord) error
}

type SaveNewsPolicy struct {
	writer NewsPolicyWriter
	now    func() time.Time
}

func NewSaveNewsPolicy(writer NewsPolicyWriter) (*SaveNewsPolicy, error) {
	if writer == nil {
		return nil, ErrNewsPolicyStore
	}
	return &SaveNewsPolicy{writer: writer, now: time.Now}, nil
}

// Execute 覆盖保存当前策略。相同载荷可重复保存。
func (u *SaveNewsPolicy) Execute(
	ctx context.Context,
	policyType, policyRef string,
	payload []byte,
) error {
	if u == nil || u.writer == nil || u.now == nil || ctx == nil {
		return ErrNewsPolicyStore
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	sum := sha256.Sum256(payload)
	value := domain.NewsPolicyRecord{
		PolicyType: policyType, PolicyRef: policyRef,
		Payload: append([]byte(nil), payload...), PayloadHash: hex.EncodeToString(sum[:]),
		UpdatedAt: u.now().UTC(),
	}
	if err := domain.ValidateNewsPolicyRecord(value); err != nil {
		return errors.Join(ErrNewsPolicyStore, err)
	}
	if err := u.writer.SaveNewsPolicy(ctx, value); err != nil {
		return err
	}
	return ctx.Err()
}
