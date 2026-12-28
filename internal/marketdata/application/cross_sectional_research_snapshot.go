package application

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/authorization"
	"example.com/stock-analysis-flow/internal/marketdata/normalize"
	"example.com/stock-analysis-flow/internal/marketdata/snapshotport"
)

var ErrCrossSectionalResearchSnapshotCreationUnavailable = errors.New("cross-sectional research snapshot creator unavailable")

// CrossSectionalResearchCreateRequest 是单次横截面研究快照的显式输入。
// 只接受调用方给出的证券代码，不把当前证券目录伪装成历史全市场成分股。
type CrossSectionalResearchCreateRequest struct {
	Symbols                  []string
	DecisionDate             string
	HistoryStartDate         string
	OutcomeEndDate           string // Create 根据 ForwardReturnTradingDays 和冻结交易日历填充。
	ForwardReturnTradingDays int
	RequiredFields           []string
	AllowedProviderCodes     []string
	DecisionAsOf             time.Time
	ResearchSystemAsOf       time.Time
	FeatureAdjustmentBasis   app.AdjustmentBasis
	OutcomeAdjustmentBasis   app.AdjustmentBasis
}

// CrossSectionalResearchSnapshotReferences 只返回引用；实际 Payload 必须通过授权读取入口获取。

type CrossSectionalResearchBatchDecision struct {
	DecisionDate             string
	DecisionAsOf             time.Time
	ForwardReturnTradingDays int
}

type CrossSectionalResearchBatchCreateRequest struct {
	Symbols                []string
	HistoryStartDate       string
	Decisions              []CrossSectionalResearchBatchDecision
	RequiredFields         []string
	AllowedProviderCodes   []string
	ResearchSystemAsOf     time.Time
	FeatureAdjustmentBasis app.AdjustmentBasis
	OutcomeAdjustmentBasis app.AdjustmentBasis
}

type CrossSectionalResearchBatchSnapshotReferences struct {
	SnapshotRef      string
	AuthorizationRef string
}

type CrossSectionalResearchSnapshotReferences struct {
	SnapshotRef      string
	AuthorizationRef string
}

// CrossSectionalResearchSnapshotCreator 复用 Data 现有 PIT Reader 创建单日横截面快照。
type CrossSectionalResearchSnapshotCreator struct {
	identityReader app.HistoricalSecurityIdentityReader
	calendarReader app.TradingCalendarReader
	barsReader     app.DailyBarsV2Reader
	repository     snapshotport.CrossSectionalResearchSnapshotRepository
	owner          *DataAuthorizationOwner
}

// NewCrossSectionalResearchSnapshotCreator 只接受现有 Reader、快照仓储和 Data 授权 Owner。
func NewCrossSectionalResearchSnapshotCreator(
	identityReader app.HistoricalSecurityIdentityReader,
	calendarReader app.TradingCalendarReader,
	barsReader app.DailyBarsV2Reader,
	repository snapshotport.CrossSectionalResearchSnapshotRepository,
	owner *DataAuthorizationOwner,
) (*CrossSectionalResearchSnapshotCreator, error) {
	if identityReader == nil || calendarReader == nil || barsReader == nil || repository == nil || owner == nil {
		return nil, ErrCrossSectionalResearchSnapshotCreationUnavailable
	}
	return &CrossSectionalResearchSnapshotCreator{
		identityReader: identityReader, calendarReader: calendarReader,
		barsReader: barsReader, repository: repository, owner: owner,
	}, nil
}

// Create 创建 explicit_symbols 横截面快照。每证券只读取一次 Feature 和一次 Outcome 日线。
func (c *CrossSectionalResearchSnapshotCreator) Create(
	ctx context.Context,
	request CrossSectionalResearchCreateRequest,
	purpose string,
) (CrossSectionalResearchSnapshotReferences, error) {
	if c == nil || ctx == nil || c.identityReader == nil || c.calendarReader == nil ||
		c.barsReader == nil || c.repository == nil || c.owner == nil {
		return CrossSectionalResearchSnapshotReferences{}, ErrCrossSectionalResearchSnapshotCreationUnavailable
	}
	if !validCrossSectionalRequest(request) || !validCrossSectionalPurpose(purpose) {
		return CrossSectionalResearchSnapshotReferences{}, errors.New("cross-sectional research request dates, cutoffs, adjustment basis or purpose are invalid")
	}
	_, callerRef, _, err := trustedDataPrincipal(ctx)
	if err != nil {
		return CrossSectionalResearchSnapshotReferences{}, err
	}

	// 交易日历是独立主数据，按 ResearchSystemAsOf 读取，不借用日线覆盖率内部的 CalendarRef。
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return CrossSectionalResearchSnapshotReferences{}, errors.New("Asia/Shanghai timezone is unavailable")
	}
	localSystemAsOf := request.ResearchSystemAsOf.In(shanghai)
	calendarEndDate := localSystemAsOf.Format("2006-01-02")
	if localSystemAsOf.Hour() < 15 {
		calendarEndDate = localSystemAsOf.AddDate(0, 0, -1).Format("2006-01-02")
	}
	calendar, err := c.calendarReader.GetTradingCalendarAsOf(
		ctx, request.HistoryStartDate, calendarEndDate, request.ResearchSystemAsOf,
	)
	if err != nil {
		return CrossSectionalResearchSnapshotReferences{}, fmt.Errorf("read cross-sectional trading calendar: %w", err)
	}
	if strings.TrimSpace(calendar.CalendarRef) == "" || calendar.QualityStatus != app.QualityValid || !containsCrossSectionalDate(calendar.TradingDates, request.DecisionDate) ||
		calendar.StartDate != request.HistoryStartDate || calendar.EndDate != calendarEndDate ||
		!validCrossSectionalDates(calendar.TradingDates, request.HistoryStartDate, calendarEndDate) {
		return CrossSectionalResearchSnapshotReferences{}, errors.New("cross-sectional research requires a valid independent trading calendar covering the full available range")
	}
	snapshot, err := c.buildSnapshot(ctx, request, purpose, callerRef, calendar)
	if err != nil {
		return CrossSectionalResearchSnapshotReferences{}, err
	}
	if err := c.repository.SaveCrossSectionalResearchSnapshot(ctx, snapshot); err != nil {
		return CrossSectionalResearchSnapshotReferences{}, fmt.Errorf("persist cross-sectional research snapshot: %w", err)
	}
	authorizationRef, err := c.owner.IssueFor(ctx, snapshot.Manifest.SnapshotRef, purpose, authorization.CrossSectionalResearchPolicyRef)
	if err != nil {
		return CrossSectionalResearchSnapshotReferences{}, fmt.Errorf("cross-sectional snapshot persisted but authorization was not issued: %w", err)
	}
	return CrossSectionalResearchSnapshotReferences{
		SnapshotRef: snapshot.Manifest.SnapshotRef, AuthorizationRef: authorizationRef,
	}, nil
}

// CreateBatch 使用同一份冻结交易日历构建全部子快照，最后只保存和授权父级批次。
func (c *CrossSectionalResearchSnapshotCreator) CreateBatch(
	ctx context.Context,
	request CrossSectionalResearchBatchCreateRequest,
	purpose string,
) (CrossSectionalResearchBatchSnapshotReferences, error) {
	if c == nil || ctx == nil || c.identityReader == nil || c.calendarReader == nil ||
		c.barsReader == nil || c.repository == nil || c.owner == nil {
		return CrossSectionalResearchBatchSnapshotReferences{}, ErrCrossSectionalResearchSnapshotCreationUnavailable
	}
	batchRepository, ok := c.repository.(snapshotport.CrossSectionalResearchBatchSnapshotRepository)
	if !ok {
		return CrossSectionalResearchBatchSnapshotReferences{}, errors.New("cross-sectional batch snapshot repository unavailable")
	}
	symbols, err := canonicalCrossSectionalSymbols(request.Symbols)
	if err != nil {
		return CrossSectionalResearchBatchSnapshotReferences{}, err
	}
	if !validCrossSectionalDate(request.HistoryStartDate) || !validCrossSectionalPurpose(purpose) ||
		len(request.Decisions) < 2 || len(request.Decisions) > app.MaxCrossSectionalResearchBatchSize ||
		request.ResearchSystemAsOf.IsZero() || !validCrossSectionalUTC(request.ResearchSystemAsOf) ||
		!validCrossSectionalAdjustmentBasis(request.FeatureAdjustmentBasis) ||
		!validCrossSectionalAdjustmentBasis(request.OutcomeAdjustmentBasis) ||
		!validCrossSectionalStringSet(request.RequiredFields, true) ||
		!containsCrossSectionalDate(request.RequiredFields, "close") ||
		!validCrossSectionalRequiredFields(request.RequiredFields) ||
		!validCrossSectionalStringSet(request.AllowedProviderCodes, true) {
		return CrossSectionalResearchBatchSnapshotReferences{}, errors.New("cross-sectional batch request is invalid")
	}
	_, callerRef, _, err := trustedDataPrincipal(ctx)
	if err != nil {
		return CrossSectionalResearchBatchSnapshotReferences{}, err
	}
	previousDate := ""
	for _, decision := range request.Decisions {
		if !validCrossSectionalDate(decision.DecisionDate) || decision.DecisionDate < request.HistoryStartDate ||
			decision.DecisionDate <= previousDate || decision.ForwardReturnTradingDays <= 0 ||
			decision.DecisionAsOf.IsZero() || !validCrossSectionalUTC(decision.DecisionAsOf) ||
			request.ResearchSystemAsOf.Before(decision.DecisionAsOf) {
			return CrossSectionalResearchBatchSnapshotReferences{}, errors.New("cross-sectional batch decisions must be ordered and have valid PIT cutoffs")
		}
		previousDate = decision.DecisionDate
	}
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return CrossSectionalResearchBatchSnapshotReferences{}, errors.New("Asia/Shanghai timezone is unavailable")
	}
	localSystemAsOf := request.ResearchSystemAsOf.In(shanghai)
	calendarEndDate := localSystemAsOf.Format("2006-01-02")
	if localSystemAsOf.Hour() < 15 {
		calendarEndDate = localSystemAsOf.AddDate(0, 0, -1).Format("2006-01-02")
	}
	calendar, err := c.calendarReader.GetTradingCalendarAsOf(ctx, request.HistoryStartDate, calendarEndDate, request.ResearchSystemAsOf)
	if err != nil {
		return CrossSectionalResearchBatchSnapshotReferences{}, fmt.Errorf("read cross-sectional batch trading calendar: %w", err)
	}
	if strings.TrimSpace(calendar.CalendarRef) == "" || calendar.QualityStatus != app.QualityValid ||
		calendar.StartDate != request.HistoryStartDate || calendar.EndDate != calendarEndDate ||
		!validCrossSectionalDates(calendar.TradingDates, request.HistoryStartDate, calendarEndDate) {
		return CrossSectionalResearchBatchSnapshotReferences{}, errors.New("cross-sectional batch requires one valid calendar covering the full range")
	}
	payload := app.CrossSectionalResearchBatchPayload{
		SchemaVersion: app.CrossSectionalResearchBatchSchemaVersion,
		PayloadKind:   app.CrossSectionalResearchBatchPayloadKind,
		CallerRef:     callerRef, PurposeCode: purpose,
		ResearchSystemAsOf: request.ResearchSystemAsOf.UTC().Format(time.RFC3339Nano),
		TradingCalendarRef: calendar.CalendarRef,
		Snapshots:          make([]app.CrossSectionalResearchSnapshot, 0, len(request.Decisions)),
		QualityStatus:      app.QualityValid, Warnings: []string{},
	}
	for _, decision := range request.Decisions {
		if err := ctx.Err(); err != nil {
			return CrossSectionalResearchBatchSnapshotReferences{}, err
		}
		childRequest := CrossSectionalResearchCreateRequest{
			Symbols: symbols, DecisionDate: decision.DecisionDate, HistoryStartDate: request.HistoryStartDate,
			ForwardReturnTradingDays: decision.ForwardReturnTradingDays,
			RequiredFields:           append([]string(nil), request.RequiredFields...),
			AllowedProviderCodes:     append([]string(nil), request.AllowedProviderCodes...),
			DecisionAsOf:             decision.DecisionAsOf.UTC(), ResearchSystemAsOf: request.ResearchSystemAsOf.UTC(),
			FeatureAdjustmentBasis: request.FeatureAdjustmentBasis,
			OutcomeAdjustmentBasis: request.OutcomeAdjustmentBasis,
		}
		child, buildErr := c.buildSnapshot(ctx, childRequest, purpose, callerRef, calendar)
		if buildErr != nil {
			return CrossSectionalResearchBatchSnapshotReferences{}, fmt.Errorf("build child snapshot for %s: %w", decision.DecisionDate, buildErr)
		}
		payload.Snapshots = append(payload.Snapshots, child)
		if child.Payload.QualityStatus != app.QualityValid {
			payload.QualityStatus = app.QualityDegraded
		}
		payload.Warnings = append(payload.Warnings, child.Payload.Warnings...)
	}
	payload.Warnings = canonicalCrossSectionalWarnings(payload.Warnings)
	batch, err := app.BuildCrossSectionalResearchBatchSnapshot(payload)
	if err != nil {
		return CrossSectionalResearchBatchSnapshotReferences{}, fmt.Errorf("build cross-sectional research batch: %w", err)
	}
	if err := batchRepository.SaveCrossSectionalResearchBatchSnapshot(ctx, batch); err != nil {
		return CrossSectionalResearchBatchSnapshotReferences{}, fmt.Errorf("persist cross-sectional research batch: %w", err)
	}
	authorizationRef, err := c.owner.IssueFor(ctx, batch.SnapshotRef, purpose, authorization.CrossSectionalResearchPolicyRef)
	if err != nil {
		return CrossSectionalResearchBatchSnapshotReferences{}, fmt.Errorf("cross-sectional batch persisted but authorization was not issued: %w", err)
	}
	return CrossSectionalResearchBatchSnapshotReferences{SnapshotRef: batch.SnapshotRef, AuthorizationRef: authorizationRef}, nil
}

// buildSnapshot 只负责用已冻结的交易日历构建单日 Payload，不持久化也不签发授权。
// 单日和多日批次共用这段逻辑，避免两套 PIT 读取和数据降级规则逐渐分叉。
func (c *CrossSectionalResearchSnapshotCreator) buildSnapshot(
	ctx context.Context,
	request CrossSectionalResearchCreateRequest,
	purpose, callerRef string,
	calendar app.TradingCalendarSnapshot,
) (app.CrossSectionalResearchSnapshot, error) {
	symbols, err := canonicalCrossSectionalSymbols(request.Symbols)
	if err != nil {
		return app.CrossSectionalResearchSnapshot{}, err
	}
	if !validCrossSectionalRequest(request) || !validCrossSectionalPurpose(purpose) || strings.TrimSpace(callerRef) == "" {
		return app.CrossSectionalResearchSnapshot{}, errors.New("cross-sectional research request or caller is invalid")
	}
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return app.CrossSectionalResearchSnapshot{}, errors.New("Asia/Shanghai timezone is unavailable")
	}
	featureDates, availableOutcomeDates := splitCrossSectionalTradingDates(calendar.TradingDates, request.DecisionDate)
	if len(featureDates) == 0 || len(availableOutcomeDates) < request.ForwardReturnTradingDays {
		return app.CrossSectionalResearchSnapshot{}, errors.New("trading calendar does not contain the requested forward-return trading days")
	}
	outcomeDates := append([]string(nil), availableOutcomeDates[:request.ForwardReturnTradingDays]...)
	request.OutcomeEndDate = outcomeDates[len(outcomeDates)-1]
	if !validCrossSectionalOutcomeCutoff(request.OutcomeEndDate, request.ResearchSystemAsOf, shanghai) {
		return app.CrossSectionalResearchSnapshot{}, errors.New("outcome trading window is not complete at ResearchSystemAsOf")
	}

	payload := app.CrossSectionalResearchPayload{
		SchemaVersion:                  app.CrossSectionalResearchPayloadSchemaVersion,
		PayloadKind:                    app.CrossSectionalResearchPayloadKind,
		DecisionDate:                   request.DecisionDate,
		DecisionAsOf:                   request.DecisionAsOf.UTC().Format(time.RFC3339Nano),
		ResearchSystemAsOf:             request.ResearchSystemAsOf.UTC().Format(time.RFC3339Nano),
		HistoryStartDate:               request.HistoryStartDate,
		OutcomeEndDate:                 request.OutcomeEndDate,
		FeatureAdjustmentBasis:         request.FeatureAdjustmentBasis,
		FeatureAdjustmentReferenceDate: request.DecisionDate,
		OutcomeAdjustmentBasis:         request.OutcomeAdjustmentBasis,
		OutcomeAdjustmentReferenceDate: request.OutcomeEndDate,
		TradingCalendarRef:             calendar.CalendarRef,
		FeatureTradingDates:            featureDates,
		OutcomeTradingDates:            outcomeDates,
		UniverseKind:                   "explicit_symbols",
		UniverseComplete:               true,
		ExpectedMemberCount:            len(symbols),
		Securities:                     make([]app.CrossSectionalResearchSecurity, 0, len(symbols)),
		QualityStatus:                  app.QualityValid,
		Warnings:                       []string{},
	}
	sourceVersions := map[string]string{}
	conflictingSources := make(map[string]struct{})
	for _, symbol := range symbols {
		if err := ctx.Err(); err != nil {
			return app.CrossSectionalResearchSnapshot{}, err
		}
		member, security, sources, warnings := c.readCrossSectionalSecurity(ctx, symbol, request, featureDates, outcomeDates)
		if err := ctx.Err(); err != nil {
			return app.CrossSectionalResearchSnapshot{}, err
		}
		payload.Securities = append(payload.Securities, security)
		if security.Membership.SourceRef == "explicit_symbols" {
			sourceVersions["explicit_symbols"] = "user-supplied-symbol-list-v1"
		}
		for source, version := range sources {
			if previous, exists := sourceVersions[source]; exists && previous != version {
				payload.Warnings = append(payload.Warnings, "cross_sectional_source_interface_version_conflict:"+source)
				conflictingSources[source] = struct{}{}
				continue
			}
			sourceVersions[source] = version
		}
		_ = member
		payload.Warnings = append(payload.Warnings, warnings...)
		if security.QualityStatus != app.QualityValid {
			payload.QualityStatus = app.QualityDegraded
		}
	}
	for source := range conflictingSources {
		delete(sourceVersions, source)
	}
	for index := range payload.Securities {
		security := &payload.Securities[index]
		if _, conflict := conflictingSources[security.Membership.IdentitySourceRef]; conflict {
			invalidateCrossSectionalHistoricalIdentity(security, "historical_identity_source_version_conflict")
		}
		featureBars := security.FeatureBars[:0]
		for _, bar := range security.FeatureBars {
			if _, conflict := conflictingSources[bar.SourceRef]; conflict {
				security.MissingReasons = append(security.MissingReasons, "feature_source_version_conflict")
				continue
			}
			featureBars = append(featureBars, bar)
		}
		security.FeatureBars = featureBars
		outcomeBars := security.OutcomeBars[:0]
		for _, bar := range security.OutcomeBars {
			if _, conflict := conflictingSources[bar.SourceRef]; conflict {
				security.MissingReasons = append(security.MissingReasons, "outcome_source_version_conflict")
				continue
			}
			outcomeBars = append(outcomeBars, bar)
		}
		security.OutcomeBars = outcomeBars
		if _, conflict := conflictingSources[security.OutcomeBaseSourceRef]; conflict && security.OutcomeBaseClose != nil {
			security.OutcomeBaseClose = nil
			security.OutcomeBaseTradeDate = ""
			security.OutcomeBaseAdjustmentBasis = ""
			security.OutcomeBaseSourceRef = ""
			security.OutcomeBaseQualityStatus = ""
			security.OutcomeBaseEvidence = nil
			security.OutcomeBaseAdjustmentAlgorithmVersion = ""
			security.MissingReasons = append(security.MissingReasons, "outcome_base_source_version_conflict")
		}
		if len(security.FeatureBars) == 0 && len(security.MissingReasons) == 0 {
			security.MissingReasons = append(security.MissingReasons, "feature_daily_bars_empty")
		}
		security.MissingReasons = canonicalCrossSectionalWarnings(security.MissingReasons)
		if len(security.MissingReasons) > 0 {
			security.QualityStatus = app.QualityDegraded
			payload.QualityStatus = app.QualityDegraded
		}
	}
	normalizeCrossSectionalAdjustmentVersions(&payload)
	pruneUnusedCrossSectionalSources(payload, sourceVersions)
	payload.Warnings = canonicalCrossSectionalWarnings(payload.Warnings)
	sources := make([]app.CrossSectionalResearchSource, 0, len(sourceVersions))
	for source, version := range sourceVersions {
		if source == "explicit_symbols" {
			sources = append(sources, app.CrossSectionalResearchSource{
				SourceRef: source, SourceKind: "user_input", SourceVersion: version,
			})
			continue
		}
		sources = append(sources, app.CrossSectionalResearchSource{
			SourceRef: source, SourceKind: "provider", ProviderInterfaceVersion: version,
		})
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].SourceRef < sources[j].SourceRef })

	snapshot, err := app.BuildCrossSectionalResearchSnapshot(payload, sources, callerRef, purpose)
	if err != nil {
		return app.CrossSectionalResearchSnapshot{}, fmt.Errorf("build cross-sectional research snapshot: %w", err)
	}
	return snapshot, nil
}

func (c *CrossSectionalResearchSnapshotCreator) readCrossSectionalSecurity(
	ctx context.Context, symbol string, request CrossSectionalResearchCreateRequest, featureDates, outcomeDates []string,
) (app.HistoricalSecurityIdentitySnapshot, app.CrossSectionalResearchSecurity, map[string]string, []string) {
	identity, identityErr := c.identityReader.GetHistoricalSecurityIdentityAsOf(
		ctx, symbol, request.DecisionDate, request.DecisionAsOf,
	)
	membership := app.CrossSectionalResearchMembership{
		SecurityID:       "CN_SECURITY_SYMBOL:" + symbol,
		IdentifierKind:   "normalized_symbol",
		Symbol:           symbol,
		StatusOnDecision: "historical_identity_unavailable",
		SourceRef:        "explicit_symbols",
		QualityStatus:    app.QualityDegraded,
	}
	security := app.CrossSectionalResearchSecurity{
		Membership: membership, FeatureBars: []app.CrossSectionalResearchBar{},
		OutcomeBars: []app.CrossSectionalResearchBar{}, QualityStatus: app.QualityDegraded,
		MissingReasons: []string{},
	}
	sources := map[string]string{}
	sourceVersionConflicts := make(map[string]struct{})
	warnings := []string{}
	recordSource := func(source, version string) {
		if previous, exists := sources[source]; exists && previous != version {
			sourceVersionConflicts[source] = struct{}{}
			warnings = append(warnings, "cross_sectional_source_interface_version_conflict:"+source)
			return
		}
		sources[source] = version
	}
	identityUsable := identityErr == nil && identity.Symbol == symbol && strings.TrimSpace(identity.Identifier) != "" && strings.TrimSpace(identity.IdentifierKind) != "" && strings.TrimSpace(identity.Source) != "" && strings.TrimSpace(identity.SourceVersion) != ""
	if identityUsable {
		security.Membership.SecurityID = identity.Identifier
		security.Membership.IdentifierKind = identity.IdentifierKind
		security.Membership.Name = identity.SecurityName
		security.Membership.QualityStatus = identity.QualityStatus
		if identity.Source != "" && identity.SourceVersion != "" {
			security.Membership.IdentitySourceRef = identity.Source
			recordSource(identity.Source, identity.SourceVersion)
		}
		switch {
		case identity.ListingStatusKnown && !identity.ListedByDate:
			security.Membership.StatusOnDecision = "listing_date_after_decision_date"
			security.MissingReasons = append(security.MissingReasons, "security_not_listed_on_decision_date")
			return identity, security, sources, warnings
		case identity.ListingStatusKnown && identity.ListedByDate:
			security.Membership.StatusOnDecision = "listing_date_on_or_before_decision_date"
		default:
			security.Membership.StatusOnDecision = "listing_date_unknown"
			security.MissingReasons = append(security.MissingReasons, "historical_listing_identity_unknown")
			return identity, security, sources, warnings
		}
		if identity.QualityStatus != app.QualityValid {
			security.MissingReasons = append(security.MissingReasons, "historical_identity_quality_degraded")
		}
	} else {
		security.MissingReasons = append(security.MissingReasons, "historical_security_identity_unavailable")
		warnings = append(warnings, "cross_sectional_identity_unavailable:"+symbol)
		return identity, security, sources, warnings
	}

	featureCutoff := request.DecisionAsOf.UTC()
	feature, featureErr := c.barsReader.GetDailyBarsV2(ctx, app.DailyBarsQuery{
		Symbol: symbol, StartDate: request.HistoryStartDate, EndDate: request.DecisionDate,
		Limit: 10000, AdjustmentBasis: request.FeatureAdjustmentBasis, SystemObservedAtCutoff: &featureCutoff,
		AllowedProviderCodes: append([]string(nil), request.AllowedProviderCodes...),
	})
	if featureErr != nil {
		if ctx.Err() != nil {
			return identity, security, sources, warnings
		}
		security.MissingReasons = append(security.MissingReasons, "feature_daily_bars_unavailable")
		warnings = append(warnings, "cross_sectional_feature_bars_unavailable:"+symbol)
	} else {
		for _, warning := range feature.Warnings {
			warnings = append(warnings, "feature:"+symbol+":"+warning)
		}
		for _, warning := range feature.CoverageEvidence.Warnings {
			warnings = append(warnings, "feature_coverage:"+symbol+":"+warning)
		}
		if !feature.CoverageEvidence.CoverageSufficient {
			security.MissingReasons = append(security.MissingReasons, "feature_daily_bars_coverage_insufficient")
		}
		for _, bar := range feature.Bars {
			if bar.AdjustmentBasis != request.FeatureAdjustmentBasis || !containsCrossSectionalDate(featureDates, bar.TradeDate) {
				security.MissingReasons = append(security.MissingReasons, "feature_bar_outside_frozen_calendar_or_adjustment")
				continue
			}
			if request.FeatureAdjustmentBasis != app.AdjustmentNone && bar.AdjustmentReferenceDate != request.DecisionDate {
				security.MissingReasons = append(security.MissingReasons, "feature_adjustment_reference_date_mismatch")
				continue
			}
			mapped, ok := mapCrossSectionalResearchBar(bar)
			if !ok {
				security.MissingReasons = append(security.MissingReasons, "feature_bar_exact_source_evidence_unavailable")
				continue
			}
			applyCrossSectionalRequiredFields(&mapped, request.RequiredFields, &security.MissingReasons)
			security.FeatureBars = append(security.FeatureBars, mapped)
			recordSource(bar.Source, bar.SourceVersion)
		}
		if feature.QualityStatus != app.QualityValid {
			security.MissingReasons = append(security.MissingReasons, "feature_daily_bars_quality_degraded")
		}
		if len(security.FeatureBars) == 0 {
			security.MissingReasons = append(security.MissingReasons, "feature_daily_bars_empty")
		}
	}

	outcomeCutoff := request.ResearchSystemAsOf.UTC()
	outcome, outcomeErr := c.barsReader.GetDailyBarsV2(ctx, app.DailyBarsQuery{
		Symbol: symbol, StartDate: request.DecisionDate, EndDate: request.OutcomeEndDate,
		Limit: 10000, AdjustmentBasis: request.OutcomeAdjustmentBasis, SystemObservedAtCutoff: &outcomeCutoff,
		AllowedProviderCodes: append([]string(nil), request.AllowedProviderCodes...),
	})
	if outcomeErr != nil {
		if ctx.Err() != nil {
			return identity, security, sources, warnings
		}
		security.MissingReasons = append(security.MissingReasons, "outcome_daily_bars_unavailable")
		warnings = append(warnings, "cross_sectional_outcome_bars_unavailable:"+symbol)
	} else {
		for _, warning := range outcome.Warnings {
			warnings = append(warnings, "outcome:"+symbol+":"+warning)
		}
		for _, warning := range outcome.CoverageEvidence.Warnings {
			warnings = append(warnings, "outcome_coverage:"+symbol+":"+warning)
		}
		if !outcome.CoverageEvidence.CoverageSufficient {
			security.MissingReasons = append(security.MissingReasons, "outcome_daily_bars_coverage_insufficient")
		}
		for _, bar := range outcome.Bars {
			if bar.TradeDate != request.DecisionDate && (bar.AdjustmentBasis != request.OutcomeAdjustmentBasis || !containsCrossSectionalDate(outcomeDates, bar.TradeDate)) {
				security.MissingReasons = append(security.MissingReasons, "outcome_bar_outside_frozen_calendar_or_adjustment")
				continue
			}
			if request.OutcomeAdjustmentBasis != app.AdjustmentNone && bar.AdjustmentReferenceDate != request.OutcomeEndDate {
				security.MissingReasons = append(security.MissingReasons, "outcome_adjustment_reference_date_mismatch")
				continue
			}
			mapped, ok := mapCrossSectionalResearchBar(bar)
			if !ok {
				security.MissingReasons = append(security.MissingReasons, "outcome_bar_exact_source_evidence_unavailable")
				continue
			}
			applyCrossSectionalRequiredFields(&mapped, request.RequiredFields, &security.MissingReasons)
			if bar.TradeDate == request.DecisionDate {
				if bar.AdjustmentBasis == request.OutcomeAdjustmentBasis && bar.ExactValues != nil && bar.ExactValues.Close != "" && bar.ExactValues.CloseEvidence != nil {
					value := bar.ExactValues.Close
					security.OutcomeBaseClose = &value
					security.OutcomeBaseTradeDate = bar.TradeDate
					security.OutcomeBaseAdjustmentBasis = request.OutcomeAdjustmentBasis
					security.OutcomeBaseSourceRef = bar.Source
					security.OutcomeBaseQualityStatus = bar.QualityStatus
					if security.OutcomeBaseQualityStatus == "" {
						security.OutcomeBaseQualityStatus = app.QualityUnknown
					}
					if security.OutcomeBaseQualityStatus != app.QualityValid {
						security.MissingReasons = append(security.MissingReasons, "outcome_base_close_quality_degraded")
					}
					security.OutcomeBaseEvidence = mapCrossSectionalEvidence(bar.ExactValues.CloseEvidence)
					algorithm := bar.AdjustmentAlgorithmVersion
					if algorithm == "" && request.OutcomeAdjustmentBasis == app.AdjustmentNone {
						algorithm = "none"
					}
					security.OutcomeBaseAdjustmentAlgorithmVersion = algorithm
					recordSource(bar.Source, bar.SourceVersion)
				} else {
					security.MissingReasons = append(security.MissingReasons, "outcome_base_close_unavailable")
				}
				continue
			}
			security.OutcomeBars = append(security.OutcomeBars, mapped)
			recordSource(bar.Source, bar.SourceVersion)
		}
		if security.OutcomeBaseClose == nil {
			security.MissingReasons = append(security.MissingReasons, "outcome_base_close_unavailable")
		}
		if outcome.QualityStatus != app.QualityValid {
			security.MissingReasons = append(security.MissingReasons, "outcome_daily_bars_quality_degraded")
		}
		if len(security.OutcomeBars) == 0 {
			security.MissingReasons = append(security.MissingReasons, "outcome_forward_bars_empty")
		}
	}
	for source := range sourceVersionConflicts {
		delete(sources, source)
	}
	if _, conflict := sourceVersionConflicts[security.Membership.IdentitySourceRef]; conflict {
		invalidateCrossSectionalHistoricalIdentity(&security, "historical_identity_source_version_conflict")
	}
	featureBars := security.FeatureBars[:0]
	for _, bar := range security.FeatureBars {
		if _, conflict := sourceVersionConflicts[bar.SourceRef]; conflict {
			security.MissingReasons = append(security.MissingReasons, "feature_source_version_conflict")
			continue
		}
		featureBars = append(featureBars, bar)
	}
	security.FeatureBars = featureBars
	outcomeBars := security.OutcomeBars[:0]
	for _, bar := range security.OutcomeBars {
		if _, conflict := sourceVersionConflicts[bar.SourceRef]; conflict {
			security.MissingReasons = append(security.MissingReasons, "outcome_source_version_conflict")
			continue
		}
		outcomeBars = append(outcomeBars, bar)
	}
	security.OutcomeBars = outcomeBars
	if _, conflict := sourceVersionConflicts[security.OutcomeBaseSourceRef]; conflict && security.OutcomeBaseClose != nil {
		security.OutcomeBaseClose = nil
		security.OutcomeBaseTradeDate = ""
		security.OutcomeBaseAdjustmentBasis = ""
		security.OutcomeBaseSourceRef = ""
		security.OutcomeBaseQualityStatus = ""
		security.OutcomeBaseEvidence = nil
		security.OutcomeBaseAdjustmentAlgorithmVersion = ""
		security.MissingReasons = append(security.MissingReasons, "outcome_base_source_version_conflict")
	}
	if len(security.FeatureBars) == 0 {
		security.MissingReasons = append(security.MissingReasons, "feature_daily_bars_empty")
	}
	if security.Membership.SourceRef == "explicit_symbols" {
		sources["explicit_symbols"] = "user-supplied-symbol-list-v1"
	}
	security.MissingReasons = canonicalCrossSectionalWarnings(security.MissingReasons)
	if len(security.MissingReasons) == 0 && len(security.FeatureBars) > 0 {
		security.QualityStatus = app.QualityValid
	} else {
		security.QualityStatus = app.QualityDegraded
	}
	return identity, security, sources, warnings
}

func mapCrossSectionalResearchBar(bar app.DailyBar) (app.CrossSectionalResearchBar, bool) {
	if bar.TradeDate == "" || strings.TrimSpace(bar.Source) == "" || strings.TrimSpace(bar.SourceVersion) == "" ||
		bar.ExactValues == nil || bar.ExactValues.Close == "" || !validCrossSectionalEvidence(bar.ExactValues.CloseEvidence) {
		return app.CrossSectionalResearchBar{}, false
	}
	quality := bar.QualityStatus
	if quality == "" {
		quality = app.QualityUnknown
	}
	algorithm := bar.AdjustmentAlgorithmVersion
	if algorithm == "" && bar.AdjustmentBasis == app.AdjustmentNone {
		algorithm = "none"
	}
	if algorithm == "" {
		return app.CrossSectionalResearchBar{}, false
	}
	return app.CrossSectionalResearchBar{
		TradeDate:                  bar.TradeDate,
		Open:                       optionalCrossSectionalValueWithEvidence(bar.ExactValues.Open, bar.ExactValues.OpenEvidence),
		High:                       optionalCrossSectionalValueWithEvidence(bar.ExactValues.High, bar.ExactValues.HighEvidence),
		Low:                        optionalCrossSectionalValueWithEvidence(bar.ExactValues.Low, bar.ExactValues.LowEvidence),
		Close:                      optionalCrossSectionalValue(bar.ExactValues.Close),
		Volume:                     optionalCrossSectionalValueWithEvidence(bar.ExactValues.RawVolume, bar.ExactValues.RawVolumeEvidence),
		Amount:                     optionalCrossSectionalValueWithEvidence(crossSectionalOptionalString(bar.ExactValues.AmountCNY), bar.ExactValues.AmountCNYEvidence),
		AdjustmentBasis:            bar.AdjustmentBasis,
		AdjustmentAlgorithmVersion: algorithm,
		TradingStatus:              "traded",
		SourceRef:                  bar.Source, ProviderCode: bar.Source,
		QualityStatus: quality, QualityReasons: append([]string(nil), bar.QualityReasons...),
		OpenEvidence:   mapCrossSectionalEvidence(bar.ExactValues.OpenEvidence),
		HighEvidence:   mapCrossSectionalEvidence(bar.ExactValues.HighEvidence),
		LowEvidence:    mapCrossSectionalEvidence(bar.ExactValues.LowEvidence),
		CloseEvidence:  mapCrossSectionalEvidence(bar.ExactValues.CloseEvidence),
		VolumeEvidence: mapCrossSectionalEvidence(bar.ExactValues.RawVolumeEvidence),
		AmountEvidence: mapCrossSectionalEvidence(bar.ExactValues.AmountCNYEvidence),
	}, true
}

func validCrossSectionalEvidence(value *app.DailyBarDecimalEvidence) bool {
	return value != nil && strings.TrimSpace(value.EvidenceKind) != "" && strings.TrimSpace(value.SourceToken) != ""
}

func mapCrossSectionalEvidence(value *app.DailyBarDecimalEvidence) *app.CrossSectionalResearchDecimalEvidence {
	if value == nil {
		return nil
	}
	return &app.CrossSectionalResearchDecimalEvidence{
		EvidenceKind: value.EvidenceKind, SourceToken: value.SourceToken,
		SourceFractionDigits: cloneInt(value.SourceFractionDigits), ProtocolScale: cloneInt(value.ProtocolScale),
		UnitConversionFactor: value.UnitConversionFactor,
	}
}

func crossSectionalOptionalString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func optionalCrossSectionalValueWithEvidence(value string, evidence *app.DailyBarDecimalEvidence) *string {
	if !validCrossSectionalEvidence(evidence) {
		return nil
	}
	return optionalCrossSectionalValue(value)
}

func optionalCrossSectionalValue(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	copy := value
	return &copy
}

func containsCrossSectionalDate(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func invalidateCrossSectionalHistoricalIdentity(security *app.CrossSectionalResearchSecurity, reason string) {
	security.Membership.IdentitySourceRef = ""
	security.Membership.SecurityID = "CN_SECURITY_SYMBOL:" + security.Membership.Symbol
	security.Membership.IdentifierKind = "normalized_symbol"
	security.Membership.Name = ""
	security.Membership.StatusOnDecision = "historical_identity_unavailable"
	security.Membership.QualityStatus = app.QualityDegraded
	security.FeatureBars = nil
	security.OutcomeBars = nil
	security.OutcomeBaseClose = nil
	security.OutcomeBaseTradeDate = ""
	security.OutcomeBaseAdjustmentBasis = ""
	security.OutcomeBaseSourceRef = ""
	security.OutcomeBaseQualityStatus = ""
	security.OutcomeBaseEvidence = nil
	security.OutcomeBaseAdjustmentAlgorithmVersion = ""
	security.QualityStatus = app.QualityDegraded
	security.MissingReasons = append(security.MissingReasons, reason)
}

func normalizeCrossSectionalAdjustmentVersions(payload *app.CrossSectionalResearchPayload) {
	// 算法版本属于具体证券的数据序列，不要求整个证券池使用同一实现版本。
	// 只有全体数据版本一致时才填写快照级摘要；版本不同时保留每根 K 线的真实版本。
	if payload.FeatureAdjustmentBasis == app.AdjustmentNone {
		payload.FeatureAdjustmentAlgorithmVersion = "none"
	} else {
		payload.FeatureAdjustmentAlgorithmVersion = commonCrossSectionalFeatureAlgorithm(payload.Securities)
	}
	if payload.OutcomeAdjustmentBasis == app.AdjustmentNone {
		payload.OutcomeAdjustmentAlgorithmVersion = "none"
	} else {
		payload.OutcomeAdjustmentAlgorithmVersion = commonCrossSectionalOutcomeAlgorithm(payload.Securities)
	}
	for index := range payload.Securities {
		security := &payload.Securities[index]
		if len(security.FeatureBars) != len(payload.FeatureTradingDates) {
			security.MissingReasons = append(security.MissingReasons, "feature_daily_bars_coverage_gap")
		}
		if len(security.OutcomeBars) != len(payload.OutcomeTradingDates) {
			security.MissingReasons = append(security.MissingReasons, "outcome_daily_bars_coverage_gap")
		}
		if security.OutcomeBaseClose == nil {
			security.MissingReasons = append(security.MissingReasons, "outcome_base_close_unavailable")
		}
		security.MissingReasons = canonicalCrossSectionalWarnings(security.MissingReasons)
		if len(security.MissingReasons) > 0 {
			security.QualityStatus = app.QualityDegraded
			payload.QualityStatus = app.QualityDegraded
		}
	}
}

func commonCrossSectionalFeatureAlgorithm(securities []app.CrossSectionalResearchSecurity) string {
	if len(securities) == 0 {
		return ""
	}
	version := ""
	for _, security := range securities {
		for _, bar := range security.FeatureBars {
			if version == "" {
				version = bar.AdjustmentAlgorithmVersion
				continue
			}
			if version != bar.AdjustmentAlgorithmVersion {
				return ""
			}
		}
	}
	if version == "" {
		return ""
	}
	return version
}

func commonCrossSectionalOutcomeAlgorithm(securities []app.CrossSectionalResearchSecurity) string {
	if len(securities) == 0 {
		return ""
	}
	version := ""
	observe := func(candidate string) bool {
		if candidate == "" {
			return false
		}
		if version == "" {
			version = candidate
			return true
		}
		return version == candidate
	}
	for _, security := range securities {
		if security.OutcomeBaseClose != nil && !observe(security.OutcomeBaseAdjustmentAlgorithmVersion) {
			return ""
		}
		for _, bar := range security.OutcomeBars {
			if !observe(bar.AdjustmentAlgorithmVersion) {
				return ""
			}
		}
	}
	return version
}

func pruneUnusedCrossSectionalSources(payload app.CrossSectionalResearchPayload, sources map[string]string) {
	used := make(map[string]struct{}, len(sources))
	for _, security := range payload.Securities {
		used[security.Membership.SourceRef] = struct{}{}
		if security.Membership.IdentitySourceRef != "" {
			used[security.Membership.IdentitySourceRef] = struct{}{}
		}
		if security.OutcomeBaseClose != nil {
			used[security.OutcomeBaseSourceRef] = struct{}{}
		}
		for _, bar := range security.FeatureBars {
			used[bar.SourceRef] = struct{}{}
		}
		for _, bar := range security.OutcomeBars {
			used[bar.SourceRef] = struct{}{}
		}
	}
	for source := range sources {
		if _, exists := used[source]; !exists {
			delete(sources, source)
		}
	}
}

func canonicalCrossSectionalSymbols(values []string) ([]string, error) {
	if len(values) == 0 || len(values) > 500 {
		return nil, errors.New("cross-sectional explicit_symbols requires between 1 and 500 symbols")
	}
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, raw := range values {
		symbol, err := normalize.NormalizeSymbol(raw)
		if err != nil {
			return nil, fmt.Errorf("invalid explicit cross-sectional symbol %q: %w", raw, err)
		}
		if _, exists := seen[symbol]; exists {
			return nil, fmt.Errorf("duplicate explicit cross-sectional symbol %q", symbol)
		}
		seen[symbol] = struct{}{}
		result = append(result, symbol)
	}
	sort.Strings(result)
	return result, nil
}

// validCrossSectionalUTC 接受任意零时区偏移的时间位置，不依赖 Go Location 指针身份。
func validCrossSectionalUTC(value time.Time) bool {
	if value.IsZero() {
		return false
	}
	_, offset := value.Zone()
	return offset == 0
}

func validCrossSectionalRequest(request CrossSectionalResearchCreateRequest) bool {
	if !validCrossSectionalDate(request.DecisionDate) || !validCrossSectionalDate(request.HistoryStartDate) ||
		request.HistoryStartDate > request.DecisionDate || request.ForwardReturnTradingDays <= 0 || request.DecisionAsOf.IsZero() ||
		request.ResearchSystemAsOf.IsZero() || !validCrossSectionalUTC(request.DecisionAsOf) ||
		!validCrossSectionalUTC(request.ResearchSystemAsOf) || request.ResearchSystemAsOf.Before(request.DecisionAsOf) ||
		!validCrossSectionalAdjustmentBasis(request.FeatureAdjustmentBasis) || !validCrossSectionalAdjustmentBasis(request.OutcomeAdjustmentBasis) ||
		!validCrossSectionalStringSet(request.RequiredFields, true) || !containsCrossSectionalDate(request.RequiredFields, "close") || !validCrossSectionalRequiredFields(request.RequiredFields) ||
		!validCrossSectionalStringSet(request.AllowedProviderCodes, true) {
		return false
	}
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	localDecisionAsOf := request.DecisionAsOf.In(shanghai)
	return err == nil && localDecisionAsOf.Format("2006-01-02") == request.DecisionDate && localDecisionAsOf.Hour() >= 15
}

func validCrossSectionalOutcomeCutoff(endDate string, asOf time.Time, shanghai *time.Location) bool {
	local := asOf.In(shanghai)
	localDate := local.Format("2006-01-02")
	if localDate > endDate {
		return true
	}
	return localDate == endDate && local.Hour() >= 15
}

func validCrossSectionalStringSet(values []string, allowEmpty bool) bool {
	if len(values) == 0 {
		return allowEmpty
	}
	for index, value := range values {
		if strings.TrimSpace(value) == "" || value != strings.TrimSpace(value) ||
			(index > 0 && values[index-1] >= value) {
			return false
		}
	}
	return true
}

func applyCrossSectionalRequiredFields(bar *app.CrossSectionalResearchBar, fields []string, missingReasons *[]string) {
	for _, field := range fields {
		var value *string
		var evidence *app.CrossSectionalResearchDecimalEvidence
		switch field {
		case "open":
			value, evidence = bar.Open, bar.OpenEvidence
		case "high":
			value, evidence = bar.High, bar.HighEvidence
		case "low":
			value, evidence = bar.Low, bar.LowEvidence
		case "close":
			value, evidence = bar.Close, bar.CloseEvidence
		case "volume":
			value, evidence = bar.Volume, bar.VolumeEvidence
		case "amount":
			value, evidence = bar.Amount, bar.AmountEvidence
		}
		if value == nil || evidence == nil {
			reason := "required_field_missing:" + bar.TradeDate + ":" + field
			bar.QualityReasons = append(bar.QualityReasons, reason)
			*missingReasons = append(*missingReasons, reason)
		}
	}
}

func validCrossSectionalAdjustmentBasis(value app.AdjustmentBasis) bool {
	return value == app.AdjustmentNone || value == app.AdjustmentForward || value == app.AdjustmentBackward
}

func validCrossSectionalRequiredFields(fields []string) bool {
	for _, field := range fields {
		switch field {
		case "open", "high", "low", "close", "volume", "amount":
		default:
			return false
		}
	}
	return true
}

func validCrossSectionalPurpose(value string) bool {
	return value == "quant_analysis" || value == "research_analysis" || value == "risk_review"
}

func validCrossSectionalDate(value string) bool {
	parsed, err := time.Parse("2006-01-02", value)
	return err == nil && parsed.Format("2006-01-02") == value
}

func validCrossSectionalDates(values []string, start, end string) bool {
	if len(values) == 0 {
		return false
	}
	previous := ""
	for _, value := range values {
		if !validCrossSectionalDate(value) || value < start || value > end || previous != "" && value <= previous {
			return false
		}
		previous = value
	}
	return true
}

func splitCrossSectionalTradingDates(values []string, decisionDate string) ([]string, []string) {
	feature := make([]string, 0, len(values))
	outcome := make([]string, 0, len(values))
	for _, value := range values {
		if value <= decisionDate {
			feature = append(feature, value)
		} else {
			outcome = append(outcome, value)
		}
	}
	return feature, outcome
}

func canonicalCrossSectionalWarnings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func cloneInt(value *int) *int {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}
