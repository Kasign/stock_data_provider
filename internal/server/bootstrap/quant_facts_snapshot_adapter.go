package bootstrap

import (
	"errors"
	"fmt"
)

// validateQuantFactsSnapshotReferences checks the shared two-reference contract.
// The Data facts types and Quant DTO mappings remain explicit in their adapters.
func validateQuantFactsSnapshotReferences(snapshotRef, authorizationRef, factsName string) error {
	if snapshotRef == "" || authorizationRef == "" {
		return fmt.Errorf("Data returned empty %s references", factsName)
	}
	return nil
}

// verifyQuantFactsSnapshot keeps the independent transport-boundary integrity check
// while sharing its error context across the three Data-to-Quant facts adapters.
func verifyQuantFactsSnapshot(factsName string, verify func() error) error {
	if verify == nil {
		return errors.New("Data Snapshot verifier is unavailable")
	}
	if err := verify(); err != nil {
		return fmt.Errorf("Data returned an invalid %s Snapshot: %w", factsName, err)
	}
	return nil
}

// validateQuantFactsSnapshotIdentity checks only the fields common to all fact
// snapshots. Payload-specific fields are still mapped and validated by each adapter.
func validateQuantFactsSnapshotIdentity(
	requestedRef, requestedPurpose, actualRef, actualPurpose,
	actualPayloadKind, expectedPayloadKind, factsName string,
) error {
	if actualRef != requestedRef || actualPurpose != requestedPurpose {
		return fmt.Errorf("Data authorized %s Snapshot identity does not match the requested reference and purpose", factsName)
	}
	if actualPayloadKind != expectedPayloadKind {
		return fmt.Errorf("Data authorized Snapshot payload kind is not %s", factsName)
	}
	return nil
}
