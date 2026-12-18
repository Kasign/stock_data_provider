package bootstrap

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateQuantFactsSnapshotReferencesRequiresBothRefs(t *testing.T) {
	for _, tc := range []struct {
		name, snapshotRef, authorizationRef string
		wantErr                             bool
	}{
		{name: "both refs", snapshotRef: "snapshot", authorizationRef: "authorization"},
		{name: "missing snapshot", authorizationRef: "authorization", wantErr: true},
		{name: "missing authorization", snapshotRef: "snapshot", wantErr: true},
		{name: "both missing", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateQuantFactsSnapshotReferences(tc.snapshotRef, tc.authorizationRef, "order-book facts")
			if (err != nil) != tc.wantErr {
				t.Fatalf("validation error = %v, wantErr=%t", err, tc.wantErr)
			}
		})
	}
}

func TestVerifyQuantFactsSnapshotPreservesVerificationCause(t *testing.T) {
	want := errors.New("payload fingerprint mismatch")
	err := verifyQuantFactsSnapshot("trading-status facts", func() error { return want })
	if !errors.Is(err, want) || !strings.Contains(err.Error(), "trading-status facts") {
		t.Fatalf("verification error = %v, want wrapped cause and facts context", err)
	}
}

func TestValidateQuantFactsSnapshotIdentityChecksRefPurposeAndPayloadKind(t *testing.T) {
	valid := func() error {
		return validateQuantFactsSnapshotIdentity(
			"snapshot", "risk", "snapshot", "risk", "order_book_facts", "order_book_facts", "order-book facts",
		)
	}
	if err := valid(); err != nil {
		t.Fatalf("valid identity rejected: %v", err)
	}
	for _, tc := range []struct {
		name, actualRef, actualPurpose, actualKind string
	}{
		{name: "snapshot ref mismatch", actualRef: "other", actualPurpose: "risk", actualKind: "order_book_facts"},
		{name: "purpose mismatch", actualRef: "snapshot", actualPurpose: "other", actualKind: "order_book_facts"},
		{name: "payload kind mismatch", actualRef: "snapshot", actualPurpose: "risk", actualKind: "trading_status_facts"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateQuantFactsSnapshotIdentity(
				"snapshot", "risk", tc.actualRef, tc.actualPurpose, tc.actualKind, "order_book_facts", "order-book facts",
			)
			if err == nil {
				t.Fatal("mismatched snapshot identity must be rejected")
			}
		})
	}
}
