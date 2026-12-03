// Package bootstrap assembles Quant-owned Application services and Stage adapters.
package bootstrap

import (
	"errors"
	"time"

	"example.com/stock-analysis-flow/internal/quant/application"
	"example.com/stock-analysis-flow/internal/quant/contract"
	"example.com/stock-analysis-flow/internal/quant/registry"
	"example.com/stock-analysis-flow/internal/quant/stage"
)

// newSMA20StageAdapter assembles the Quant-owned SMA Application service and Stage adapter.
// Data snapshot creation and authorized reading remain Root-provided Data adapters.
func newSMA20StageAdapter(
	snapshots stage.DailyBarsCloseSeriesSnapshotCreator,
	reader application.CloseSeriesSnapshotReader,
	repository contract.ResultRepository,
	now func() time.Time,
) (*stage.SMA20Adapter, error) {
	if snapshots == nil || reader == nil || repository == nil || now == nil {
		return nil, errors.New("Quant SMA20 Stage dependencies are incomplete")
	}
	quantRegistry, err := registry.NewProductionRegistry()
	if err != nil {
		return nil, err
	}
	service, err := application.NewCreateSMAService(reader, quantRegistry, repository, now)
	if err != nil {
		return nil, err
	}
	return stage.NewSMA20Adapter(snapshots, service)
}

// newFactorStageAdapter assembles the Quant-owned Factor Application service and Stage adapter.
func newFactorStageAdapter(
	snapshots stage.DailyBarsCloseSeriesSnapshotCreator,
	reader application.CloseSeriesSnapshotReader,
	repository contract.ResultRepository,
	now func() time.Time,
) (*stage.FactorAdapter, error) {
	if snapshots == nil || reader == nil || repository == nil || now == nil {
		return nil, errors.New("Quant Factor Stage dependencies are incomplete")
	}
	quantRegistry, err := registry.NewProductionRegistry()
	if err != nil {
		return nil, err
	}
	service, err := application.NewCreateFactorService(reader, quantRegistry, repository, now)
	if err != nil {
		return nil, err
	}
	return stage.NewFactorAdapter(snapshots, service)
}

// newTrendStageAdapter assembles the Quant-owned Trend Application service and Stage adapter.
func newTrendStageAdapter(
	snapshots stage.DailyBarsCloseSeriesSnapshotCreator,
	reader application.CloseSeriesSnapshotReader,
	repository contract.ResultRepository,
	now func() time.Time,
) (*stage.TrendAdapter, error) {
	if snapshots == nil || reader == nil || repository == nil || now == nil {
		return nil, errors.New("Quant Trend Stage dependencies are incomplete")
	}
	quantRegistry, err := registry.NewProductionRegistry()
	if err != nil {
		return nil, err
	}
	service, err := application.NewCreateTrendService(reader, quantRegistry, repository, now)
	if err != nil {
		return nil, err
	}
	return stage.NewTrendAdapter(snapshots, service)
}

// newRiskStageAdapter assembles the Quant-owned Risk Application service and Stage adapter.
// The Root supplies Data adapters and the Researchflow-backed decision ID generator.
func newRiskStageAdapter(
	facts stage.TradingFactsSnapshotCreator,
	factsReader application.TradingFactsReader,
	orderBooks stage.OrderBookSnapshotCreator,
	orderBookReader application.OrderBookFactsReader,
	limitPools stage.LimitPoolSnapshotCreator,
	limitPoolReader application.LimitPoolFactsReader,
	decisions application.RiskDecisionIDGenerator,
	repository contract.ResultRepository,
	now func() time.Time,
) (*stage.RiskAdapter, error) {
	if facts == nil || factsReader == nil || orderBooks == nil || orderBookReader == nil ||
		limitPools == nil || limitPoolReader == nil || decisions == nil || repository == nil || now == nil {
		return nil, errors.New("Quant Risk Stage dependencies are incomplete")
	}
	service, err := application.NewCreateRiskService(
		factsReader, orderBookReader, limitPoolReader, decisions, repository, now,
	)
	if err != nil {
		return nil, err
	}
	return stage.NewRiskAdapter(facts, orderBooks, limitPools, service)
}
