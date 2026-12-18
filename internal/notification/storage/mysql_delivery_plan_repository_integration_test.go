package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/notification/application"
	"example.com/stock-analysis-flow/internal/notification/domain"
	platformstorage "example.com/stock-analysis-flow/internal/platform/storage"
)

func TestNotificationMariaDBDeliveryPlanRepositoryIntegration(t *testing.T) {
	dsn := os.Getenv("NOTIFICATION_MARIADB_TEST_DSN")
	if dsn == "" {
		t.Skip("set NOTIFICATION_MARIADB_TEST_DSN to run Notification MariaDB integration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	db, err := openNotificationIntegrationDB(t, ctx, dsn)
	if err != nil {
		t.Fatalf("open MariaDB through Platform Storage: %v", err)
	}
	defer db.Close()
	if err := platformstorage.ApplyMigrations(ctx, db, "notification", Migrations()); err != nil {
		t.Fatalf("apply Notification migrations: %v", err)
	}
	repository, err := NewMySQLDeliveryPlanRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	plan := integrationDeliveryPlan()
	plan.PlanFingerprint, err = plan.CalculateFingerprint()
	if err != nil {
		t.Fatal(err)
	}
	created, duplicate, err := repository.CreateOrGet(ctx, plan, application.DeliveryInitialization{MaxAttempts: 3, DeadlineAfter: 30 * time.Minute})
	if err != nil || duplicate || created.DeliveryID != plan.DeliveryID {
		t.Fatalf("first create: duplicate=%v plan=%+v err=%v", duplicate, created, err)
	}
	deliveryRepository, err := NewMySQLDeliveryRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	initialDelivery, found, err := deliveryRepository.Get(ctx, plan.DeliveryID)
	if err != nil || !found || initialDelivery.Status != domain.DeliveryQueued ||
		initialDelivery.Version != 1 || initialDelivery.AttemptCount != 0 ||
		initialDelivery.MaxAttempts != 3 || !initialDelivery.DeadlineAt.After(initialDelivery.CreatedAt) {
		t.Fatalf("plan create must atomically materialize queued Delivery: found=%v delivery=%+v err=%v", found, initialDelivery, err)
	}
	replayed, duplicate, err := repository.CreateOrGet(ctx, plan, application.DeliveryInitialization{MaxAttempts: 5, DeadlineAfter: 60 * time.Minute})
	if err != nil || !duplicate || replayed.DeliveryID != plan.DeliveryID {
		t.Fatalf("same plan replay must return the persisted immutable snapshot: duplicate=%v plan=%+v err=%v", duplicate, replayed, err)
	}
	afterReplay, found, err := deliveryRepository.Get(ctx, plan.DeliveryID)
	if err != nil || !found || afterReplay.MaxAttempts != initialDelivery.MaxAttempts ||
		!afterReplay.DeadlineAt.Equal(initialDelivery.DeadlineAt) || afterReplay.Status != domain.DeliveryQueued {
		t.Fatalf("plan replay must not rewrite Delivery initialization: found=%v delivery=%+v err=%v", found, afterReplay, err)
	}

	conflict := plan
	conflict.PayloadFingerprint = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	conflict.PlanFingerprint, err = conflict.CalculateFingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repository.CreateOrGet(ctx, conflict, application.DeliveryInitialization{MaxAttempts: 3, DeadlineAfter: 30 * time.Minute}); !errors.Is(err, domain.ErrDeliveryPlanConflict) {
		t.Fatalf("changed immutable plan must conflict, got %v", err)
	}

	// A different business tuple with a reused DeliveryID must not be mistaken
	// for an idempotent replay of the original plan.
	idCollision := plan
	idCollision.EventID = plan.EventID + "-other"
	idCollision.PlanFingerprint, err = idCollision.CalculateFingerprint()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repository.CreateOrGet(ctx, idCollision, application.DeliveryInitialization{MaxAttempts: 3, DeadlineAfter: 30 * time.Minute}); err == nil || errors.Is(err, domain.ErrDeliveryPlanConflict) {
		t.Fatalf("delivery_id collision must remain a storage conflict, got %v", err)
	}
}

func integrationDeliveryPlan() domain.DeliveryPlan {
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	plan := domain.DeliveryPlan{
		SourceModule: "researchflow", EventID: "event-" + suffix,
		SubscriptionID: "subscription-" + suffix, SubscriptionVersion: 1,
		ChannelRef: "channel-" + suffix, ChannelConfigVersion: 1,
		TemplateID: "template-" + suffix, TemplateVersion: 1,
		PayloadFingerprint:     "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		DeliveryID:             "delivery-" + suffix,
		DeliveryIdempotencyKey: "idempotency-" + suffix,
	}
	return plan
}
