package errors

import (
	stderrors "errors"
	"fmt"
	"testing"

	notificationdomain "example.com/stock-analysis-flow/internal/notification/domain"
	notificationschema "example.com/stock-analysis-flow/internal/notification/schema"
)

func TestIsPermanentEventErrorCoversAllAuthoritativeSentinels(t *testing.T) {
	sentinels := []error{
		notificationschema.ErrUnknownSchema,
		notificationschema.ErrSourceModuleMismatch,
		notificationschema.ErrSchemaValidation,
		notificationschema.ErrInvalidEventJSON,
		notificationschema.ErrEventResourceLimitExceeded,
		notificationdomain.ErrInvalidPayloadFingerprint,
		notificationdomain.ErrPayloadFingerprintMismatch,
		notificationdomain.ErrInboxIdempotencyConflict,
	}
	for _, sentinel := range sentinels {
		if !IsPermanentEventError(fmt.Errorf("wrapped: %w", sentinel)) {
			t.Fatalf("permanent sentinel not recognized: %v", sentinel)
		}
	}
}

func TestIsPermanentEventErrorRejectsTransient(t *testing.T) {
	if IsPermanentEventError(stderrors.New("transient")) {
		t.Fatal("unrelated error must not be permanent")
	}
	if IsPermanentEventError(nil) {
		t.Fatal("nil error must not be permanent")
	}
}
