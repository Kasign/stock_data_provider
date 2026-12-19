package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/marketdata/model"
	"example.com/stock-analysis-flow/internal/marketdata/normalize"
	"example.com/stock-analysis-flow/internal/marketdata/provider"
)

func validAdjustmentFactorBasis(value model.AdjustmentFactorBasis) bool {
	return value == model.AdjustmentFactorShared ||
		value == model.AdjustmentFactorForward ||
		value == model.AdjustmentFactorBackward
}

var (
	ErrAdjustmentFactorsAsOfNotFound  = errors.New("no adjustment-factor revision with proven availability was found by research cutoff")
	ErrCorporateActionsAsOfNotFound   = errors.New("no corporate-action revision with proven availability was found by research cutoff")
	ErrAdjustmentFactorsAsOfAmbiguous = errors.New("adjustment-factor source revision is ambiguous at research cutoff")
	ErrCorporateActionsAsOfAmbiguous  = errors.New("corporate-action source revision is ambiguous at research cutoff")
)

func adjustmentFactorVisibleAsOf(value model.AdjustmentFactor, researchCutoffTime time.Time) bool {
	// fetched_at / system_observed_at 是采集审计时间，不是历史业务准入门槛。
	// 因子必须有来源可验证的公开/可用时间，不能从采集时间推导。
	return !researchCutoffTime.IsZero() && value.AvailableAt != nil &&
		!value.AvailableAt.IsZero() && !value.AvailableAt.After(researchCutoffTime)
}

func corporateActionVisibleAsOf(value model.CorporateAction, researchCutoffTime time.Time) bool {
	// 公司行动同样按来源可证明的公开时间判断；采集时间只保留审计用途。
	return !researchCutoffTime.IsZero() && value.AvailableAt != nil &&
		!value.AvailableAt.IsZero() && !value.AvailableAt.After(researchCutoffTime)
}

// RefreshAdjustmentFactors 从已注册 Provider 采集原始复权因子并追加到历史版本存储。
// Provider 没有提供 available_at 时保留 degraded；不推断因子首次公开时间。
func (s *DataService) RefreshAdjustmentFactors(ctx context.Context, rawSymbol, startDate, endDate string) ([]model.AdjustmentFactor, error) {
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, err
	}
	if !validServiceDateRange(startDate, endDate) {
		return nil, errors.New("invalid adjustment-factor date range")
	}
	if s == nil || s.store == nil {
		return nil, errors.New("MariaDB adjustment-factor storage is not enabled")
	}
	var failures []string
	for _, named := range s.providers {
		p, ok := named.(provider.AdjustmentFactorProvider)
		if !ok {
			continue
		}
		values, fetchErr := p.FetchAdjustmentFactors(ctx, symbol, startDate, endDate)
		if fetchErr != nil {
			failures = append(failures, p.Name()+": "+fetchErr.Error())
			continue
		}
		if len(values) == 0 {
			failures = append(failures, p.Name()+": empty adjustment-factor response")
			continue
		}
		now := s.nowUTC()
		valid := make([]model.AdjustmentFactor, 0, len(values))
		seen := make(map[string]struct{}, len(values))
		for _, value := range values {
			date, dateErr := time.Parse("2006-01-02", value.TradeDate)
			if dateErr != nil || date.Format("2006-01-02") != value.TradeDate ||
				(startDate != "" && value.TradeDate < startDate) || (endDate != "" && value.TradeDate > endDate) ||
				value.Factor <= 0 || math.IsNaN(value.Factor) || math.IsInf(value.Factor, 0) ||
				(value.PriceOffsetCNY != nil && (math.IsNaN(*value.PriceOffsetCNY) || math.IsInf(*value.PriceOffsetCNY, 0))) ||
				!validAdjustmentFactorBasis(model.NormalizeAdjustmentFactorBasis(value.Basis)) ||
				func() bool {
					got, normalizeErr := normalize.NormalizeSymbol(value.Symbol)
					return normalizeErr != nil || got != symbol
				}() ||
				strings.TrimSpace(value.Source) != p.Name() || !hasIdentifiableSourceVersion(value.SourceVersion) ||
				value.FetchedAt.IsZero() || value.FetchedAt.After(now.Add(time.Minute)) ||
				(value.ProviderTime != nil && value.ProviderTime.IsZero()) {
				fetchErr = fmt.Errorf("provider returned invalid adjustment-factor contract for %s", value.TradeDate)
				break
			}
			identity := value.TradeDate + "|" + string(model.NormalizeAdjustmentFactorBasis(value.Basis))
			if _, exists := seen[identity]; exists {
				fetchErr = fmt.Errorf("provider returned duplicate adjustment factor for %s (%s)", value.TradeDate, value.Basis)
				break
			}
			seen[identity] = struct{}{}
			value.Basis = model.NormalizeAdjustmentFactorBasis(value.Basis)
			if value.AvailableAt != nil && (value.AvailableAt.IsZero() || value.AvailableAt.After(value.FetchedAt)) {
				fetchErr = fmt.Errorf("provider returned invalid available_at for adjustment factor %s", value.TradeDate)
				break
			}
			valid = append(valid, value)
		}
		if fetchErr != nil {
			failures = append(failures, p.Name()+": "+fetchErr.Error())
			continue
		}
		if err := s.store.SaveAdjustmentFactors(ctx, valid); err != nil {
			return nil, fmt.Errorf("persist %s adjustment factors: %w", p.Name(), err)
		}
		return valid, nil
	}
	if len(failures) == 0 {
		return nil, errors.New("no enabled adjustment-factor provider")
	}
	return nil, fmt.Errorf("all adjustment-factor providers failed: %s", strings.Join(failures, "; "))
}

// AdjustmentFactorsAsOf 按来源 available_at 选择历史因子；采集与观察时间只作审计。
func (s *DataService) AdjustmentFactorsAsOf(ctx context.Context, rawSymbol, startDate, endDate string, asOf time.Time) ([]model.AdjustmentFactor, error) {
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, err
	}
	// 先检查接收者和存储依赖，再读取当前时间，避免 nil DataService 在校验截止时间时 panic。
	if s == nil || s.store == nil {
		return nil, errors.New("MariaDB adjustment-factor storage is not enabled")
	}
	if !validServiceDateRange(startDate, endDate) || asOf.IsZero() || asOf.After(s.nowUTC()) {
		return nil, errors.New("invalid adjustment-factor as_of query")
	}
	values, err := s.store.ListAdjustmentFactorsAsOf(ctx, symbol, startDate, endDate, asOf)
	if err != nil {
		return nil, wrapPITStorageFailure(err)
	}
	out, err := selectAdjustmentFactorVersionsAsOf(values, asOf)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, ErrAdjustmentFactorsAsOfNotFound
	}
	return out, nil
}

// RefreshCorporateActions 采集并追加保存公司行动修订；没有公告可用时间的事件仍保留来源质量状态。
func (s *DataService) RefreshCorporateActions(ctx context.Context, rawSymbol, startDate, endDate string) ([]model.CorporateAction, error) {
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, err
	}
	if !validServiceDateRange(startDate, endDate) {
		return nil, errors.New("invalid corporate-action date range")
	}
	if s == nil || s.store == nil {
		return nil, errors.New("MariaDB corporate-action storage is not enabled")
	}
	var failures []string
	for _, named := range s.providers {
		p, ok := named.(provider.CorporateActionProvider)
		if !ok {
			continue
		}
		values, fetchErr := p.FetchCorporateActions(ctx, symbol, startDate, endDate)
		if fetchErr != nil {
			failures = append(failures, p.Name()+": "+fetchErr.Error())
			continue
		}
		if len(values) == 0 {
			failures = append(failures, p.Name()+": empty corporate-action response")
			continue
		}
		for i := range values {
			eventSymbol, symbolErr := normalize.NormalizeSymbol(values[i].Symbol)
			eventDate := values[i].ExDate
			if eventDate == "" {
				eventDate = values[i].AnnouncementDate
			}
			if symbolErr != nil || eventSymbol != symbol || eventDate == "" ||
				(startDate != "" && eventDate < startDate) || (endDate != "" && eventDate > endDate) {
				fetchErr = fmt.Errorf("provider returned corporate action outside requested symbol/date scope: %s", values[i].ProviderEventID)
				break
			}
			if values[i].Source != p.Name() || !hasIdentifiableSourceVersion(values[i].SourceVersion) {
				fetchErr = fmt.Errorf("provider returned invalid source metadata for corporate action %s", values[i].ProviderEventID)
				break
			}
			if values[i].FetchedAt.IsZero() {
				fetchErr = fmt.Errorf("provider returned corporate action without fetched_at")
				break
			}
			if values[i].AvailableAt != nil && (values[i].AvailableAt.IsZero() || values[i].AvailableAt.After(values[i].FetchedAt)) {
				fetchErr = fmt.Errorf("provider returned invalid available_at for corporate action %s", values[i].ProviderEventID)
				break
			}
		}
		if fetchErr != nil {
			failures = append(failures, p.Name()+": "+fetchErr.Error())
			continue
		}
		if err := s.store.SaveCorporateActions(ctx, values); err != nil {
			return nil, fmt.Errorf("persist %s corporate actions: %w", p.Name(), err)
		}
		return values, nil
	}
	if len(failures) == 0 {
		return nil, errors.New("no enabled corporate-action provider")
	}
	return nil, fmt.Errorf("all corporate-action providers failed: %s", strings.Join(failures, "; "))
}

// CorporateActionsAsOf 按来源 available_at 选择历史公司行动；采集与观察时间只作审计。
func (s *DataService) CorporateActionsAsOf(ctx context.Context, rawSymbol, startDate, endDate string, asOf time.Time) ([]model.CorporateAction, error) {
	symbol, err := normalize.NormalizeSymbol(rawSymbol)
	if err != nil {
		return nil, err
	}
	// 先检查接收者和存储依赖，再读取当前时间，避免 nil DataService 在校验截止时间时 panic。
	if s == nil || s.store == nil {
		return nil, errors.New("MariaDB corporate-action storage is not enabled")
	}
	if !validServiceDateRange(startDate, endDate) || asOf.IsZero() || asOf.After(s.nowUTC()) {
		return nil, errors.New("invalid corporate-action as_of query")
	}
	values, err := s.store.ListCorporateActionsAsOf(ctx, symbol, startDate, endDate, asOf)
	if err != nil {
		return nil, wrapPITStorageFailure(err)
	}
	out, err := selectCorporateActionVersionsAsOf(values, asOf)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, ErrCorporateActionsAsOfNotFound
	}
	return out, nil
}

func adjustmentFactorBusinessFingerprint(value model.AdjustmentFactor) (string, error) {
	value.SourceVersion = ""
	value.FetchedAt = time.Time{}
	value.SystemObservedAt = nil
	value.RecordedAt = nil
	value.QualityStatus = ""
	value.QualityReasons = nil
	if value.AvailableAt != nil {
		availableAt := value.AvailableAt.UTC()
		value.AvailableAt = &availableAt
	}
	payload, err := json.Marshal(value)
	return string(payload), err
}

func corporateActionBusinessFingerprint(value model.CorporateAction) (string, error) {
	value.SourceVersion = ""
	value.FetchedAt = time.Time{}
	value.SystemObservedAt = nil
	value.RecordedAt = nil
	value.QualityStatus = ""
	value.QualityReasons = nil
	if value.AvailableAt != nil {
		availableAt := value.AvailableAt.UTC()
		value.AvailableAt = &availableAt
	}
	payload, err := json.Marshal(value)
	return string(payload), err
}

func sourceRevisionQualityRank(status model.QualityStatus) int {
	switch status {
	case model.QualityValid:
		return 3
	case model.QualityDegraded:
		return 2
	case model.QualityUnknown:
		return 1
	default:
		return 0
	}
}

// preferPITDuplicateMetadata 只在业务内容完全一致时选择更好的质量或稳定的适配器版本标签。
func preferPITDuplicateMetadata(candidateVersion string, candidateQuality model.QualityStatus,
	currentVersion string, currentQuality model.QualityStatus) bool {
	candidateRank, currentRank := sourceRevisionQualityRank(candidateQuality), sourceRevisionQualityRank(currentQuality)
	if candidateRank != currentRank {
		return candidateRank > currentRank
	}
	return candidateVersion < currentVersion
}

func selectAdjustmentFactorVersionsAsOf(values []model.AdjustmentFactor, asOf time.Time) ([]model.AdjustmentFactor, error) {
	selected := make([]model.AdjustmentFactor, 0, len(values))
	positions := make(map[string]int, len(values))
	fingerprints := make(map[string]string, len(values))
	for _, value := range values {
		if !adjustmentFactorVisibleAsOf(value, asOf) {
			continue
		}
		key := strings.Join([]string{value.Symbol, value.TradeDate, value.Source, string(model.NormalizeAdjustmentFactorBasis(value.Basis))}, "|")
		fingerprint, err := adjustmentFactorBusinessFingerprint(value)
		if err != nil {
			return nil, fmt.Errorf("fingerprint adjustment-factor revision: %w", err)
		}
		position, exists := positions[key]
		if !exists {
			positions[key] = len(selected)
			fingerprints[key] = fingerprint
			selected = append(selected, value)
			continue
		}
		current := selected[position]
		if value.AvailableAt.After(*current.AvailableAt) {
			selected[position] = value
			fingerprints[key] = fingerprint
			continue
		}
		if value.AvailableAt.Equal(*current.AvailableAt) {
			if fingerprint != fingerprints[key] {
				return nil, fmt.Errorf("%w: %s %s %s", ErrAdjustmentFactorsAsOfAmbiguous, value.Symbol, value.TradeDate, value.Source)
			}
			if preferPITDuplicateMetadata(value.SourceVersion, value.QualityStatus, current.SourceVersion, current.QualityStatus) {
				selected[position] = value
			}
		}
	}
	return selected, nil
}

func selectCorporateActionVersionsAsOf(values []model.CorporateAction, asOf time.Time) ([]model.CorporateAction, error) {
	selected := make([]model.CorporateAction, 0, len(values))
	positions := make(map[string]int, len(values))
	fingerprints := make(map[string]string, len(values))
	for _, value := range values {
		if !corporateActionVisibleAsOf(value, asOf) {
			continue
		}
		key := strings.Join([]string{value.Symbol, value.ProviderEventID, value.Source}, "|")
		fingerprint, err := corporateActionBusinessFingerprint(value)
		if err != nil {
			return nil, fmt.Errorf("fingerprint corporate-action revision: %w", err)
		}
		position, exists := positions[key]
		if !exists {
			positions[key] = len(selected)
			fingerprints[key] = fingerprint
			selected = append(selected, value)
			continue
		}
		current := selected[position]
		if value.AvailableAt.After(*current.AvailableAt) {
			selected[position] = value
			fingerprints[key] = fingerprint
			continue
		}
		if value.AvailableAt.Equal(*current.AvailableAt) {
			if fingerprint != fingerprints[key] {
				return nil, fmt.Errorf("%w: %s %s %s", ErrCorporateActionsAsOfAmbiguous, value.Symbol, value.ProviderEventID, value.Source)
			}
			if preferPITDuplicateMetadata(value.SourceVersion, value.QualityStatus, current.SourceVersion, current.QualityStatus) {
				selected[position] = value
			}
		}
	}
	return selected, nil
}

func validServiceDateRange(startDate, endDate string) bool {
	if startDate != "" {
		value, err := time.Parse("2006-01-02", startDate)
		if err != nil || value.Format("2006-01-02") != startDate {
			return false
		}
	}
	if endDate != "" {
		value, err := time.Parse("2006-01-02", endDate)
		if err != nil || value.Format("2006-01-02") != endDate {
			return false
		}
	}
	return startDate == "" || endDate == "" || startDate <= endDate
}
