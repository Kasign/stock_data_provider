package application

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"

	"example.com/stock-analysis-flow/internal/notification/domain"
)

var (
	ErrChannelConfigNotFound              = errors.New("notification: channel config not found")
	ErrChannelConfigCorrupt               = errors.New("notification: persisted channel config is corrupt")
	ErrChannelConfigRepositoryUnavailable = errors.New("notification: channel config repository is unavailable")
)

// ChannelConfigRepository 保存当前 ChannelConfigSnapshot。
type ChannelConfigRepository interface {
	Save(ctx context.Context, snapshot domain.ChannelConfigSnapshot) (digest string, duplicate bool, err error)
	Get(ctx context.Context, channelRef string) (snapshot domain.ChannelConfigSnapshot, digest string, found bool, err error)
}

// LoadChannelConfigSnapshot 读取并校验当前渠道配置。
// Digest 内容校验由 Repository 实现负责；此处验证摘要格式、领域约束和身份，供 Server 安全装配 Adapter。
func LoadChannelConfigSnapshot(ctx context.Context, repository ChannelConfigRepository, channelRef string) (domain.ChannelConfigSnapshot, error) {
	if ctx == nil || repository == nil || strings.TrimSpace(channelRef) == "" {
		return domain.ChannelConfigSnapshot{}, ErrChannelConfigRepositoryUnavailable
	}
	if err := ctx.Err(); err != nil {
		return domain.ChannelConfigSnapshot{}, err
	}
	snapshot, digest, found, err := repository.Get(ctx, channelRef)
	if err != nil {
		return domain.ChannelConfigSnapshot{}, err
	}
	if !found {
		return domain.ChannelConfigSnapshot{}, ErrChannelConfigNotFound
	}
	if snapshot.Validate() != nil || snapshot.ChannelRef != channelRef ||
		!validChannelConfigDigest(digest) {
		return domain.ChannelConfigSnapshot{}, ErrChannelConfigCorrupt
	}
	if err := ctx.Err(); err != nil {
		return domain.ChannelConfigSnapshot{}, err
	}
	snapshot.RetryableErrorCodes = append([]string(nil), snapshot.RetryableErrorCodes...)
	return snapshot, nil
}

// SaveChannelConfigSnapshot 覆盖写入当前渠道配置。相同内容幂等。
func SaveChannelConfigSnapshot(
	ctx context.Context,
	repository ChannelConfigRepository,
	snapshot domain.ChannelConfigSnapshot,
) (domain.ChannelConfigSnapshot, string, bool, error) {
	if ctx == nil || repository == nil || strings.TrimSpace(snapshot.ChannelRef) == "" {
		return domain.ChannelConfigSnapshot{}, "", false, ErrChannelConfigRepositoryUnavailable
	}
	if err := ctx.Err(); err != nil {
		return domain.ChannelConfigSnapshot{}, "", false, err
	}
	if err := snapshot.Validate(); err != nil {
		return domain.ChannelConfigSnapshot{}, "", false, err
	}
	digest, duplicate, err := repository.Save(ctx, snapshot)
	if err != nil {
		return domain.ChannelConfigSnapshot{}, "", false, err
	}
	return snapshot, digest, duplicate, nil
}

func validChannelConfigDigest(value string) bool {
	if len(value) != 64 || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
