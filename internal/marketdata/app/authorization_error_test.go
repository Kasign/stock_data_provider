package app

import (
	"errors"
	"fmt"
	"testing"
)

func TestClassifyAuthorizationErrorRecognizesWrappedSentinels(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want AuthorizationKind
	}{
		{"denied", fmt.Errorf("policy: %w", ErrAuthorizationDenied), AuthorizationDenied},
		{"unavailable", fmt.Errorf("lookup: %w", ErrAuthorizationUnavailable), AuthorizationUnavailable},
		{"invalid", fmt.Errorf("read: %w", ErrAuthorizationInvalid), AuthorizationInvalid},
		{"unrelated", errors.New("boom"), AuthorizationNone},
		{"nil", nil, AuthorizationNone},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ClassifyAuthorizationError(tt.err); got != tt.want {
				t.Fatalf("ClassifyAuthorizationError(%v) = %q, want %q", tt.err, got, tt.want)
			}
		})
	}
}

func TestAuthorizationSentinelsAreDistinct(t *testing.T) {
	if errors.Is(ErrAuthorizationDenied, ErrAuthorizationUnavailable) ||
		errors.Is(ErrAuthorizationDenied, ErrAuthorizationInvalid) ||
		errors.Is(ErrAuthorizationUnavailable, ErrAuthorizationInvalid) {
		t.Fatal("authorization sentinels must be distinct")
	}
}
