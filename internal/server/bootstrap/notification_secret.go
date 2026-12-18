package bootstrap

import (
	"context"
	"errors"
	"net/url"
	"strings"

	notificationbootstrap "example.com/stock-analysis-flow/internal/notification/bootstrap"
	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
)

// notificationEnvSecretResolver 只接受 env://ENV_KEY 格式的 SecretRef。
// 环境变量值始终以 Platform Secret 传递，不转换为普通字符串或写入日志。
type notificationEnvSecretResolver struct {
	env platformconfig.Env
}

var _ notificationbootstrap.SecretResolver = (*notificationEnvSecretResolver)(nil)

func newNotificationEnvSecretResolver(env platformconfig.Env) *notificationEnvSecretResolver {
	return &notificationEnvSecretResolver{env: env}
}

func (r *notificationEnvSecretResolver) Resolve(ctx context.Context, secretRef string) (platformconfig.Secret, error) {
	if r == nil || ctx == nil || strings.TrimSpace(secretRef) == "" || secretRef != strings.TrimSpace(secretRef) {
		return platformconfig.Secret{}, errors.New("Server Notification SecretRef is invalid")
	}
	if err := ctx.Err(); err != nil {
		return platformconfig.Secret{}, err
	}
	parsed, err := url.Parse(secretRef)
	if err != nil || parsed == nil || parsed.Scheme != "env" ||
		parsed.Host == "" || parsed.Path != "" || parsed.RawPath != "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" ||
		!validNotificationSecretEnvKey(parsed.Host) {
		return platformconfig.Secret{}, errors.New("Server Notification SecretRef must use env://ENV_KEY")
	}
	secret := r.env.Secret(parsed.Host)
	if !secret.Configured() {
		return platformconfig.Secret{}, errors.New("Server Notification SecretRef points to an unconfigured environment secret")
	}
	return secret, nil
}

func validNotificationSecretEnvKey(key string) bool {
	if key == "" || len(key) > 128 {
		return false
	}
	for _, r := range key {
		if !((r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_') {
			return false
		}
	}
	return true
}
