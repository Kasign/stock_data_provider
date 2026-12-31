package storage

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/notification/domain"
)

func TestNotificationMariaDBChannelConfigRepositoryIntegration(t *testing.T) {
	dsn := os.Getenv("NOTIFICATION_MARIADB_TEST_DSN")
	if dsn == "" {
		t.Skip("set NOTIFICATION_MARIADB_TEST_DSN to run Notification MariaDB integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	db, err := openNotificationIntegrationDB(t, ctx, dsn)
	if err != nil {
		t.Fatalf("open MariaDB through Platform Storage: %v", err)
	}
	defer db.Close()
	if err := initializeNotificationSchema(ctx, db); err != nil {
		t.Fatalf("apply Notification migrations: %v", err)
	}
	repository, err := NewMySQLChannelConfigRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := domain.ChannelConfigSnapshot{
		ChannelRef: fmt.Sprintf("channel-%d", time.Now().UnixNano()), ChannelKind: "provider-a", Enabled: true, SecretRef: "secret://notification/provider-a/v1",
		Capabilities: domain.ChannelCapabilities{
			SupportsIdempotency:    domain.CapabilityUnknown,
			SupportsDeliveryLookup: domain.CapabilityUnsupported,
			SupportsRetryAfter:     domain.CapabilitySupported,
			MaxPayloadBytes:        65536,
		},
		RetryableErrorCodes: []string{"temporary_unavailable", "rate_limited"},
	}
	digest, duplicate, err := repository.Save(ctx, snapshot)
	if err != nil || duplicate || digest == "" {
		t.Fatalf("save channel config: digest=%q duplicate=%v err=%v", digest, duplicate, err)
	}
	reordered := snapshot
	reordered.RetryableErrorCodes = []string{"rate_limited", "temporary_unavailable"}
	repeatedDigest, duplicate, err := repository.Save(ctx, reordered)
	if err != nil || !duplicate || repeatedDigest != digest {
		t.Fatalf("retryable code order must be canonical: digest=%q duplicate=%v err=%v", repeatedDigest, duplicate, err)
	}
	changed := snapshot
	changed.Enabled = false
	changedDigest, duplicate, err := repository.Save(ctx, changed)
	if err != nil || duplicate || changedDigest == digest {
		t.Fatalf("changed current config must overwrite: digest=%q duplicate=%v err=%v", changedDigest, duplicate, err)
	}
	loaded, loadedDigest, found, err := repository.Get(ctx, snapshot.ChannelRef)
	if err != nil || !found || loadedDigest != changedDigest || loaded.Enabled {
		t.Fatalf("load current channel config: found=%v snapshot=%+v digest=%q err=%v", found, loaded, loadedDigest, err)
	}
	loaded.RetryableErrorCodes[0] = "mutated"
	reloaded, _, found, err := repository.Get(ctx, snapshot.ChannelRef)
	if err != nil || !found || reloaded.RetryableErrorCodes[0] == "mutated" {
		t.Fatalf("returned config must be isolated from persisted snapshot: %+v err=%v", reloaded, err)
	}

	otherChannel := snapshot
	otherChannel.ChannelRef = snapshot.ChannelRef + "-next"
	if _, duplicate, err := repository.Save(ctx, otherChannel); err != nil || duplicate {
		t.Fatalf("save second channel config: duplicate=%v err=%v", duplicate, err)
	}
	firstPage, cursor, complete, err := repository.ListPage(ctx, "", 1)
	if err != nil || complete || len(firstPage) != 1 ||
		firstPage[0].ChannelRef != snapshot.ChannelRef || cursor != snapshot.ChannelRef {
		t.Fatalf("first config page: items=%+v cursor=%+v complete=%v err=%v", firstPage, cursor, complete, err)
	}
	secondPage, _, complete, err := repository.ListPage(ctx, cursor, 1)
	if err != nil || !complete || len(secondPage) != 1 ||
		secondPage[0].ChannelRef != otherChannel.ChannelRef {
		t.Fatalf("second config page: items=%+v complete=%v err=%v", secondPage, complete, err)
	}

	// 当前配置已是 enabled=false；改回 true 才会破坏 digest，才能验证仓储拒绝篡改。
	if _, err := db.ExecContext(ctx, `UPDATE notification_channel_configs
		SET snapshot_json = JSON_SET(snapshot_json, '$.enabled', true)
		WHERE channel_ref = ?`, snapshot.ChannelRef); err != nil {
		t.Fatalf("tamper persisted channel config fixture: %v", err)
	}
	if _, _, found, err := repository.Get(ctx, snapshot.ChannelRef); err == nil || found {
		t.Fatalf("tampered channel config snapshot must fail digest validation: found=%v err=%v", found, err)
	}
}
