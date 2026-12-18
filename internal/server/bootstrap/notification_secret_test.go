package bootstrap

import (
	"context"
	"strings"
	"testing"

	platformconfig "example.com/stock-analysis-flow/internal/platform/config"
)

func TestNotificationEnvSecretResolver(t *testing.T) {
	const secretValue = "do-not-log-notification-secret"
	env := platformconfig.NewEnvWithLookup(func(key string) (string, bool) {
		if key == "NOTIFICATION_WECOM_PRIMARY" {
			return secretValue, true
		}
		return "", false
	})
	resolver := newNotificationEnvSecretResolver(env)
	secret, err := resolver.Resolve(context.Background(), "env://NOTIFICATION_WECOM_PRIMARY")
	if err != nil {
		t.Fatal(err)
	}
	if secret.Value() != secretValue {
		t.Fatal("resolved Platform Secret has an unexpected value")
	}
	if strings.Contains(secret.String(), secretValue) {
		t.Fatal("resolved Platform Secret formatting exposed its value")
	}

	for _, ref := range []string{
		"secret://notification/wecom/primary",
		"env://notification_wecom_primary",
		"env://NOTIFICATION_WECOM_PRIMARY/path",
		"env://NOTIFICATION_WECOM_MISSING",
		"env://NOTIFICATION_WECOM_PRIMARY?query=1",
	} {
		if _, err := resolver.Resolve(context.Background(), ref); err == nil {
			t.Errorf("invalid or unconfigured SecretRef %q must fail", ref)
		}
	}
}
