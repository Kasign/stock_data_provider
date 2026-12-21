package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/authorization"
	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/snapshotport"
)

var ErrSecurityTradingStatusFactsSnapshotCreationUnavailable = errors.New("trading-status facts snapshot creator unavailable")

// SecurityTradingStatusPITReader 只读本地 append-only 版本表，绝不回落到实时 Provider。
type SecurityTradingStatusPITReader interface {
	SecurityTradingStatusAsOf(ctx context.Context, symbol, tradeDate string, asOf time.Time) (*model.SecurityTradingStatusSnapshot, error)
}

type SecurityTradingStatusFactsSnapshotReferences struct {
	SnapshotRef      string
	AuthorizationRef string
}

// SecurityTradingStatusFactsSnapshotCreator 是交易状态事实快照的唯一生产入口。
// 它不返回 Payload；下游必须通过授权读取入口获取事实。
type SecurityTradingStatusFactsSnapshotCreator struct {
	reader     SecurityTradingStatusPITReader
	repository snapshotport.SecurityTradingStatusFactsSnapshotRepository
	owner      *DataAuthorizationOwner
}

func NewSecurityTradingStatusFactsSnapshotCreator(
	reader SecurityTradingStatusPITReader,
	repository snapshotport.SecurityTradingStatusFactsSnapshotRepository,
	owner *DataAuthorizationOwner,
) (*SecurityTradingStatusFactsSnapshotCreator, error) {
	if reader == nil || repository == nil || owner == nil {
		return nil, ErrSecurityTradingStatusFactsSnapshotCreationUnavailable
	}
	return &SecurityTradingStatusFactsSnapshotCreator{reader: reader, repository: repository, owner: owner}, nil
}

// Create 读取一次 PIT 交易状态，构建并持久化不可变事实快照，最后签发绑定的交易事实数据类授权。
// 授权签发失败时允许留下不可变快照，但绝不返回可消费引用。
func (c *SecurityTradingStatusFactsSnapshotCreator) Create(
	ctx context.Context,
	symbol, tradeDate string,
	systemAsOf time.Time,
	purpose string,
) (SecurityTradingStatusFactsSnapshotReferences, error) {
	if ctx == nil {
		return SecurityTradingStatusFactsSnapshotReferences{}, errors.New("trading-status facts snapshot context is nil")
	}
	symbol = strings.TrimSpace(symbol)
	tradeDate = strings.TrimSpace(tradeDate)
	purpose = strings.TrimSpace(purpose)
	if symbol == "" || tradeDate == "" || purpose == "" {
		return SecurityTradingStatusFactsSnapshotReferences{}, errors.New("trading-status facts snapshot identity is incomplete")
	}
	if systemAsOf.IsZero() || systemAsOf.Location() != time.UTC {
		return SecurityTradingStatusFactsSnapshotReferences{}, errors.New("trading-status facts snapshot system_as_of must be UTC")
	}
	_, callerRef, _, err := trustedDataPrincipal(ctx)
	if err != nil {
		return SecurityTradingStatusFactsSnapshotReferences{}, err
	}

	// 必须先重新读取并验证来源业务时间，不能先复用旧快照绕过历史准入。
	record, err := c.reader.SecurityTradingStatusAsOf(ctx, symbol, tradeDate, systemAsOf)
	if err != nil {
		return SecurityTradingStatusFactsSnapshotReferences{}, classifyTradingStatusReadError(err)
	}
	if record == nil {
		return SecurityTradingStatusFactsSnapshotReferences{}, &app.TradingFactsInputError{
			Reason: app.TradingFactsInputPITUnavailable,
			Detail: "source_business_record_missing",
		}
	}
	if record.AvailableAt == nil || record.AvailableAt.IsZero() {
		return SecurityTradingStatusFactsSnapshotReferences{}, &app.TradingFactsInputError{
			Reason: app.TradingFactsInputPITUnavailable,
			Detail: "source_business_available_time_unknown",
		}
	}
	if record.AvailableAt.After(systemAsOf) {
		return SecurityTradingStatusFactsSnapshotReferences{}, &app.TradingFactsInputError{
			Reason: app.TradingFactsInputPITUnavailable,
			Detail: "source_business_available_time_after_research_cutoff",
		}
	}

	payload, err := buildTradingStatusFactsPayload(record, symbol, tradeDate)
	if err != nil {
		return SecurityTradingStatusFactsSnapshotReferences{}, err
	}
	snapshot, err := app.BuildSecurityTradingStatusFactsSnapshot(
		payload, tradingStatusFactsSources(record), callerRef, purpose, systemAsOf, record.AvailableAt.UTC(),
	)
	if err != nil {
		return SecurityTradingStatusFactsSnapshotReferences{}, err
	}

	// 仅当旧快照的业务可用时间和完整 Payload 都与本次已验证结果一致时才复用。
	// Manifest.SystemAsOf 是创建审计时间，不是历史业务准入条件。
	existing, lookupErr := c.repository.GetLatestSecurityTradingStatusFactsSnapshotAtOrBefore(
		ctx, symbol, tradeDate, purpose, systemAsOf,
	)
	if lookupErr == nil {
		existingAvailableAt, parseErr := time.Parse(time.RFC3339Nano, existing.Manifest.AvailableAt)
		if parseErr != nil {
			return SecurityTradingStatusFactsSnapshotReferences{}, fmt.Errorf("existing trading-status facts snapshot has invalid available_at: %w", parseErr)
		}
		sameOwner := existing.Manifest.CallerRef == callerRef && existing.Manifest.PurposeCode == purpose
		if sameOwner && existingAvailableAt.Equal(record.AvailableAt.UTC()) &&
			existing.PayloadFingerprint == snapshot.PayloadFingerprint {
			snapshot = existing
		} else if sameOwner && !existingAvailableAt.Before(record.AvailableAt.UTC()) {
			return SecurityTradingStatusFactsSnapshotReferences{}, &app.TradingFactsInputError{
				Reason: app.TradingFactsInputPITUnavailable,
				Detail: "stored_source_business_version_conflicts_with_current_pit_record",
			}
		} else if err := c.repository.SaveSecurityTradingStatusFactsSnapshot(ctx, snapshot); err != nil {
			return SecurityTradingStatusFactsSnapshotReferences{}, err
		}
	} else if errors.Is(lookupErr, snapshotport.ErrSecurityTradingStatusFactsSnapshotNotFound) {
		if err := c.repository.SaveSecurityTradingStatusFactsSnapshot(ctx, snapshot); err != nil {
			return SecurityTradingStatusFactsSnapshotReferences{}, err
		}
	} else {
		return SecurityTradingStatusFactsSnapshotReferences{}, fmt.Errorf("lookup existing trading-status facts snapshot: %w", lookupErr)
	}

	snapshotRef := snapshot.Manifest.SnapshotRef
	if snapshotRef == "" {
		return SecurityTradingStatusFactsSnapshotReferences{}, errors.New("trading-status facts snapshot ref is empty")
	}
	authorizationRef, err := c.owner.IssueFor(ctx, snapshotRef, purpose, authorization.SecurityStatusFactsPolicyRef)
	if err != nil {
		return SecurityTradingStatusFactsSnapshotReferences{}, err
	}
	return SecurityTradingStatusFactsSnapshotReferences{
		SnapshotRef: snapshotRef, AuthorizationRef: authorizationRef,
	}, nil
}
func buildTradingStatusFactsPayload(
	record *model.SecurityTradingStatusSnapshot,
	symbol, tradeDate string,
) (app.SecurityTradingStatusFactsPayload, error) {
	if record == nil {
		return app.SecurityTradingStatusFactsPayload{}, errors.New("trading-status facts source record is required")
	}
	if record.Symbol != symbol || record.TradeDate != tradeDate {
		return app.SecurityTradingStatusFactsPayload{}, errors.New("trading-status facts source record identity does not match the request")
	}
	switch record.QualityStatus {
	case model.QualityValid, model.QualityDegraded, model.QualityUnknown:
	default:
		return app.SecurityTradingStatusFactsPayload{}, fmt.Errorf(
			"trading-status facts source record quality %q is not usable evidence", record.QualityStatus)
	}

	facts := []app.SecurityTradingStatusFact{
		tradingStatusFact(
			app.TradingFactRiskWarning,
			string(record.RiskWarningStatus),
			record.RiskWarningStatus != "" && record.RiskWarningStatus != model.RiskWarningUnknown,
			"risk_warning_status_unknown",
		),
		tradingStatusFact(
			app.TradingFactSuspension,
			string(record.SuspensionStatus),
			record.SuspensionStatus != "" && record.SuspensionStatus != model.SuspensionStatusUnknown,
			"suspension_status_unknown",
		),
		tradingStatusFact(
			app.TradingFactDelisting,
			string(record.DelistingStatus),
			record.DelistingStatus != "" && record.DelistingStatus != model.DelistingStatusUnknown,
			"delisting_status_unknown",
		),
		tradingStatusFact(
			app.TradingFactListingDate,
			record.ListingDate,
			record.ListingStatusKnown && validTradingFactsDate(record.ListingDate),
			"listing_status_unknown",
		),
		tradingStatusFact(
			app.TradingFactTradingDay,
			tradingDayValue(record.IsTradingDay),
			record.TradingDayKnown,
			"trading_day_unknown",
		),
	}

	quality := app.QualityValid
	for _, fact := range facts {
		if fact.Availability == app.TradingFactUnavailable {
			quality = app.QualityDegraded
			break
		}
	}
	if record.QualityStatus != model.QualityValid && quality == app.QualityValid {
		return app.SecurityTradingStatusFactsPayload{}, fmt.Errorf(
			"%s trading-status record has no unavailable fact to represent its quality", record.QualityStatus)
	}
	if strings.TrimSpace(record.Source) == "" {
		return app.SecurityTradingStatusFactsPayload{}, errors.New("trading-status facts source record has no source")
	}
	return app.SecurityTradingStatusFactsPayload{
		SchemaVersion: app.SecurityTradingStatusFactsPayloadSchemaVersion,
		PayloadKind:   app.SecurityTradingStatusFactsPayloadKind,
		Symbol:        symbol,
		TradeDate:     tradeDate,
		QualityStatus: quality,
		Facts:         facts,
	}, nil
}

func tradingStatusFact(key app.TradingFactKey, value string, available bool, reason string) app.SecurityTradingStatusFact {
	if available {
		return app.SecurityTradingStatusFact{
			Key: string(key), Availability: app.TradingFactAvailable, Value: value,
		}
	}
	return app.SecurityTradingStatusFact{
		Key: string(key), Availability: app.TradingFactUnavailable, UnavailableReason: reason,
	}
}

func tradingDayValue(isTradingDay bool) string {
	if isTradingDay {
		return "true"
	}
	return "false"
}

// tradingStatusFactsSources 只使用记录里真实存在的来源信息。
// SourceVersion 为空时保持 nil，不能填接口版本或空串冒称数据版本。
func tradingStatusFactsSources(record *model.SecurityTradingStatusSnapshot) []app.DailyBarsCloseSeriesSource {
	sources := make([]app.DailyBarsCloseSeriesSource, 0, 5)
	appendSource := func(sourceRef, sourceVersion string) {
		sourceRef = strings.TrimSpace(sourceRef)
		if sourceRef == "" {
			return
		}
		source := app.DailyBarsCloseSeriesSource{SourceRef: sourceRef}
		if strings.TrimSpace(sourceVersion) != "" {
			version := sourceVersion
			source.SourceVersion = &version
		}
		for _, existing := range sources {
			if existing.SourceRef == source.SourceRef &&
				((existing.SourceVersion == nil && source.SourceVersion == nil) ||
					(existing.SourceVersion != nil && source.SourceVersion != nil && *existing.SourceVersion == *source.SourceVersion)) {
				return
			}
		}
		sources = append(sources, source)
	}
	appendSource(record.Source, record.SourceVersion)
	appendSource(record.ListingDateSource, record.ListingDateSourceVersion)
	appendSource(record.RiskWarningSource, record.RiskWarningSourceVersion)
	appendSource(record.SuspensionSource, record.SuspensionSourceVersion)
	appendSource(record.SecurityNameSource, record.SecurityNameSourceVersion)
	return sources
}

func validTradingFactsDate(value string) bool {
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}

// classifyTradingStatusReadError 只把"PIT 查不到可用交易状态"分类为
// TradingFactsInputError；存储故障与参数错误保持原错误不动。
func classifyTradingStatusReadError(err error) error {
	if err == nil || !errors.Is(err, app.ErrTradingStatusPITNotFound) {
		return err
	}
	return &app.TradingFactsInputError{
		Reason: app.TradingFactsInputPITUnavailable,
		Detail: err.Error(),
	}
}
