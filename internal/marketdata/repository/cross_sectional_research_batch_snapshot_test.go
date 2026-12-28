package repository

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
)

func TestCrossSectionalResearchBatchSnapshotStorageDisabledFailsClosed(t *testing.T) {
	ref := "data_snapshot:sha256:" + strings.Repeat("0", 64)
	if err := (*Store)(nil).SaveCrossSectionalResearchBatchSnapshot(context.Background(), app.CrossSectionalResearchBatchSnapshot{}); err == nil {
		t.Fatal("SaveCrossSectionalResearchBatchSnapshot() succeeded without storage")
	}
	if _, err := (*Store)(nil).GetCrossSectionalResearchBatchSnapshot(context.Background(), ref); err == nil {
		t.Fatal("GetCrossSectionalResearchBatchSnapshot() succeeded without storage")
	}
	if err := (&Store{}).SaveCrossSectionalResearchBatchSnapshot(context.Background(), app.CrossSectionalResearchBatchSnapshot{}); err == nil {
		t.Fatal("SaveCrossSectionalResearchBatchSnapshot() succeeded with an unconfigured Store")
	}
	if _, err := (&Store{}).GetCrossSectionalResearchBatchSnapshot(context.Background(), ref); err == nil {
		t.Fatal("GetCrossSectionalResearchBatchSnapshot() succeeded with an unconfigured Store")
	}
}

// TestMariaDBCrossSectionalResearchBatchSnapshotIsImmutableAndVerifiable 验证父级批次在真实 MariaDB 中只保存一份且不可被覆盖。
func TestMariaDBCrossSectionalResearchBatchSnapshotIsImmutableAndVerifiable(t *testing.T) {
	dsn := os.Getenv("MARKET_DATA_TEST_MYSQL_DSN")
	if dsn == "" {
		dsn = os.Getenv("SERVER_RELAY_TEST_MYSQL_DSN")
	}
	if dsn == "" {
		t.Skip("MARKET_DATA_TEST_MYSQL_DSN is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store, err := OpenMySQL(ctx, dsn)
	if err != nil {
		t.Fatalf("open MariaDB: %v", err)
	}
	defer store.Close()
	if err := applyMigrationsForTest(ctx, store); err != nil {
		t.Fatalf("migrate Data schema: %v", err)
	}
	if err := store.ValidateSchema(ctx); err != nil {
		t.Fatalf("validate physical Data schema: %v", err)
	}

	batch := validRepositoryCrossSectionalResearchBatch(t)
	if err := store.SaveCrossSectionalResearchBatchSnapshot(ctx, batch); err != nil {
		t.Fatalf("save immutable batch: %v", err)
	}
	if err := store.SaveCrossSectionalResearchBatchSnapshot(ctx, batch); err != nil {
		t.Fatalf("idempotent duplicate save failed: %v", err)
	}
	loaded, err := store.GetCrossSectionalResearchBatchSnapshot(ctx, batch.SnapshotRef)
	if err != nil {
		t.Fatalf("read immutable batch: %v", err)
	}
	if err := loaded.Verify(); err != nil {
		t.Fatalf("loaded batch failed Verify: %v", err)
	}
	if loaded.SnapshotRef != batch.SnapshotRef ||
		loaded.ManifestFingerprint != batch.ManifestFingerprint ||
		loaded.PayloadFingerprint != batch.PayloadFingerprint ||
		len(loaded.Payload.Snapshots) != 2 ||
		loaded.Payload.Snapshots[0].Payload.DecisionDate != "2026-12-24" ||
		loaded.Payload.Snapshots[1].Payload.DecisionDate != "2026-12-25" {
		t.Fatalf("loaded batch differs from saved content: %+v", loaded)
	}
	if _, err := store.GetCrossSectionalResearchBatchSnapshot(ctx, "data_snapshot:sha256:"+strings.Repeat("0", 64)); !errors.Is(err, ErrCrossSectionalResearchBatchSnapshotNotFound) {
		t.Fatalf("unknown batch reference must return not-found, got %v", err)
	}

	manifestJSON, payloadJSON, err := canonicalCrossSectionalResearchBatchSnapshotJSON(batch)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(ctx, "UPDATE market_data_daily_bars_close_series_snapshots SET payload_json='{}' WHERE snapshot_ref=? AND payload_kind=?", batch.SnapshotRef, app.CrossSectionalResearchBatchPayloadKind); err != nil {
		t.Fatalf("tamper with stored batch payload: %v", err)
	}
	defer func() {
		if _, restoreErr := store.db.ExecContext(ctx, "UPDATE market_data_daily_bars_close_series_snapshots SET manifest_json=?, payload_json=? WHERE snapshot_ref=? AND payload_kind=?", string(manifestJSON), string(payloadJSON), batch.SnapshotRef, app.CrossSectionalResearchBatchPayloadKind); restoreErr != nil {
			t.Errorf("restore stored batch after integrity test: %v", restoreErr)
		}
	}()
	if _, err := store.GetCrossSectionalResearchBatchSnapshot(ctx, batch.SnapshotRef); err == nil {
		t.Fatal("tampered batch payload must fail content verification")
	}
	if err := store.SaveCrossSectionalResearchBatchSnapshot(ctx, batch); err == nil {
		t.Fatal("Save must not overwrite a conflicting immutable batch")
	}
}

// validRepositoryCrossSectionalResearchBatch 构造两日父级快照，供 MariaDB 持久化测试复用。
func validRepositoryCrossSectionalResearchBatch(t *testing.T) app.CrossSectionalResearchBatchSnapshot {
	t.Helper()
	buildChild := func(decisionDate, outcomeDate string) app.CrossSectionalResearchSnapshot {
		featureDates := []string{"2026-12-24"}
		if decisionDate == "2026-12-25" {
			featureDates = append(featureDates, "2026-12-25")
		}
		featureBars := make([]app.CrossSectionalResearchBar, 0, len(featureDates))
		for _, date := range featureDates {
			closeValue := "10.25"
			featureBars = append(featureBars, app.CrossSectionalResearchBar{
				TradeDate: date, Close: &closeValue,
				AdjustmentBasis: app.AdjustmentNone, AdjustmentAlgorithmVersion: "none",
				TradingStatus: "traded", SourceRef: "provider-a", ProviderCode: "provider-a",
				QualityStatus:  app.QualityValid,
				CloseEvidence:  &app.CrossSectionalResearchDecimalEvidence{EvidenceKind: "observed_token", SourceToken: closeValue},
				QualityReasons: []string{},
			})
		}
		baseClose, outcomeClose := "10.20", "10.30"
		payload := app.CrossSectionalResearchPayload{
			SchemaVersion: app.CrossSectionalResearchPayloadSchemaVersion,
			PayloadKind:   app.CrossSectionalResearchPayloadKind,
			DecisionDate:  decisionDate, DecisionAsOf: decisionDate + "T08:00:00Z",
			ResearchSystemAsOf: "2026-12-27T08:00:00Z", HistoryStartDate: "2026-12-24",
			OutcomeEndDate:         outcomeDate,
			FeatureAdjustmentBasis: app.AdjustmentNone, FeatureAdjustmentReferenceDate: decisionDate,
			FeatureAdjustmentAlgorithmVersion: "none",
			OutcomeAdjustmentBasis:            app.AdjustmentNone, OutcomeAdjustmentReferenceDate: outcomeDate,
			OutcomeAdjustmentAlgorithmVersion: "none",
			TradingCalendarRef:                "calendar:2026-12",
			FeatureTradingDates:               featureDates, OutcomeTradingDates: []string{outcomeDate},
			UniverseKind: "explicit_symbols", UniverseComplete: true, ExpectedMemberCount: 1,
			Securities: []app.CrossSectionalResearchSecurity{{
				Membership: app.CrossSectionalResearchMembership{
					SecurityID: "CN_SECURITY_SYMBOL:600000.SH", IdentifierKind: "normalized_symbol",
					Symbol: "600000.SH", StatusOnDecision: "listing_date_on_or_before_decision_date",
					SourceRef: "explicit_symbols", IdentitySourceRef: "security-status",
					QualityStatus: app.QualityValid,
				},
				OutcomeBaseClose: &baseClose, OutcomeBaseTradeDate: decisionDate,
				OutcomeBaseAdjustmentBasis: app.AdjustmentNone, OutcomeBaseSourceRef: "provider-a",
				OutcomeBaseQualityStatus:              app.QualityValid,
				OutcomeBaseEvidence:                   &app.CrossSectionalResearchDecimalEvidence{EvidenceKind: "observed_token", SourceToken: baseClose},
				OutcomeBaseAdjustmentAlgorithmVersion: "none",
				FeatureBars:                           featureBars,
				OutcomeBars: []app.CrossSectionalResearchBar{{
					TradeDate: outcomeDate, Close: &outcomeClose,
					AdjustmentBasis: app.AdjustmentNone, AdjustmentAlgorithmVersion: "none",
					TradingStatus: "traded", SourceRef: "provider-a", ProviderCode: "provider-a",
					QualityStatus:  app.QualityValid,
					CloseEvidence:  &app.CrossSectionalResearchDecimalEvidence{EvidenceKind: "observed_token", SourceToken: outcomeClose},
					QualityReasons: []string{},
				}},
				QualityStatus: app.QualityValid, MissingReasons: []string{},
			}},
			QualityStatus: app.QualityValid, Warnings: []string{},
		}
		snapshot, err := app.BuildCrossSectionalResearchSnapshot(payload, []app.CrossSectionalResearchSource{
			{SourceRef: "explicit_symbols", SourceKind: "user_input", SourceVersion: "user-supplied-symbol-list-v1"},
			{SourceRef: "provider-a", SourceKind: "provider", ProviderInterfaceVersion: "provider-interface-v1"},
			{SourceRef: "security-status", SourceKind: "provider", ProviderInterfaceVersion: "identity-interface-v1"},
		}, "principal:service:quant", "quant_analysis")
		if err != nil {
			t.Fatalf("build child snapshot for %s: %v", decisionDate, err)
		}
		return snapshot
	}
	payload := app.CrossSectionalResearchBatchPayload{
		SchemaVersion: app.CrossSectionalResearchBatchSchemaVersion,
		PayloadKind:   app.CrossSectionalResearchBatchPayloadKind,
		CallerRef:     "principal:service:quant", PurposeCode: "quant_analysis",
		ResearchSystemAsOf: "2026-12-27T08:00:00Z", TradingCalendarRef: "calendar:2026-12",
		Snapshots: []app.CrossSectionalResearchSnapshot{
			buildChild("2026-12-24", "2026-12-25"),
			buildChild("2026-12-25", "2026-12-26"),
		},
		QualityStatus: app.QualityValid, Warnings: []string{},
	}
	batch, err := app.BuildCrossSectionalResearchBatchSnapshot(payload)
	if err != nil {
		t.Fatalf("build parent batch snapshot: %v", err)
	}
	return batch
}
