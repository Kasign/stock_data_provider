package bootstrap

import (
	"errors"

	"example.com/stock-analysis-flow/internal/quant/application"
	"example.com/stock-analysis-flow/internal/quant/researchdata"
	"example.com/stock-analysis-flow/internal/quant/result"
	"example.com/stock-analysis-flow/internal/quant/stage"
)

func newFactorResearchStageAdapter(
	creator researchdata.ResearchDataSnapshotCreator,
	reader researchdata.ResearchDataSnapshotReader,
	repository result.Repository,
) (*stage.FactorResearchAdapter, error) {
	if creator == nil || reader == nil || repository == nil {
		return nil, errors.New("Quant FactorResearch Stage dependencies are incomplete")
	}
	service, err := application.NewCreateFactorResearchService(creator, reader, repository)
	if err != nil {
		return nil, err
	}
	return stage.NewFactorResearchAdapter(service)
}

func newFactorResearchSeriesStageAdapter(
	creator researchdata.ResearchDataSnapshotBatchCreator,
	reader researchdata.ResearchDataSnapshotBatchReader,
	repository result.Repository,
) (*stage.FactorResearchSeriesAdapter, error) {
	if creator == nil || reader == nil || repository == nil {
		return nil, errors.New("Quant FactorResearchSeries Stage dependencies are incomplete")
	}
	service, err := application.NewCreateFactorResearchSeriesService(creator, reader, repository)
	if err != nil {
		return nil, err
	}
	return stage.NewFactorResearchSeriesAdapter(service)
}
