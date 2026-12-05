package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"example.com/stock-analysis-flow/internal/llm"
	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	newsstagecontract "example.com/stock-analysis-flow/internal/news/stagecontract"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
	quantresult "example.com/stock-analysis-flow/internal/quant/result"
	researchapp "example.com/stock-analysis-flow/internal/research/application"
	researchbootstrap "example.com/stock-analysis-flow/internal/research/bootstrap"
	researchevidence "example.com/stock-analysis-flow/internal/research/evidence"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	"example.com/stock-analysis-flow/internal/researchflow/reportprojector"
	"example.com/stock-analysis-flow/internal/researchflow/resultvalidation"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

// reportProjectionPurpose is the Research purpose code used for every
// report-time Evidence read and conclusion. It is a trusted in-process constant,
// never derived from HTTP input.
const reportProjectionPurpose = string(researchevidence.PurposeResearchAnalysis)

// runEvidenceMaterializer turns the News identities a Run actually produced into
// Research Evidence, exactly once per (Run, News identity).
type runEvidenceMaterializer struct {
	identities   newscontract.RunEvidenceAssociationVerifier
	readEvidence func(context.Context, string, newscontract.GetEvidenceRequest) (newscontract.ResearchEvidenceRecord, error)
	research     researchbootstrap.Service
	ledger       researchflowbootstrap.RunEvidenceLedger
	callerRef    string
	systemAsOf   func(context.Context, string) (time.Time, error)
	now          func() time.Time
}

var _ reportprojector.ResearchEvidenceSource = (*runEvidenceMaterializer)(nil)

// ReadEvidenceForRun returns the Research Evidence records bound to this Run.
// The identity set comes only from the Run's persisted Stage outputs; the ledger
// keeps a retried finalization from importing duplicate Evidence rows.
func (m *runEvidenceMaterializer) ReadEvidenceForRun(ctx context.Context, runRef string) ([]researchapp.EvidenceRecord, error) {
	if m == nil || m.identities == nil || m.readEvidence == nil || m.research == nil || m.ledger == nil || ctx == nil {
		return nil, errors.New("report Evidence materialization is not configured")
	}
	newsIDs, err := m.identities.ListEvidenceIdentities(ctx, runRef)
	if err != nil {
		return nil, fmt.Errorf("list Run News evidence identities: %w", err)
	}
	records := make([]researchapp.EvidenceRecord, 0, len(newsIDs))
	for _, newsID := range newsIDs {
		record, err := m.evidenceFor(ctx, runRef, newsID)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	sort.Slice(records, func(i, j int) bool { return records[i].EvidenceID < records[j].EvidenceID })
	return records, nil
}

func (m *runEvidenceMaterializer) evidenceFor(ctx context.Context, runRef, newsID string) (researchapp.EvidenceRecord, error) {
	if m.systemAsOf == nil {
		return researchapp.EvidenceRecord{}, errors.New("report Evidence materialization has no Run system_as_of source")
	}
	systemAsOf, err := m.systemAsOf(ctx, runRef)
	if err != nil {
		return researchapp.EvidenceRecord{}, fmt.Errorf("read Run system_as_of for report Evidence: %w", err)
	}
	existing, found, err := m.ledger.GetRunEvidenceRef(ctx, runRef, newsID)
	if err != nil {
		return researchapp.EvidenceRecord{}, err
	}
	if found {
		return m.research.GetEvidence(ctx, researchapp.EvidenceRef{
			EvidenceID: existing, CallerRef: m.callerRef, PurposeCode: reportProjectionPurpose,
		})
	}
	importer, err := researchbootstrap.NewEvidenceImporter(
		runBoundEvidenceQuery{materializer: m, runRef: runRef}, m.research,
	)
	if err != nil {
		return researchapp.EvidenceRecord{}, fmt.Errorf("create report Evidence importer: %w", err)
	}
	imported, err := importer.ImportEvidence(ctx, researchbootstrap.EvidenceImportRequest{
		CallerRef: m.callerRef, PurposeCode: reportProjectionPurpose,
		RequestedContentLevel: string(newscontract.EvidenceContentSummary),
		SystemAsOf:            systemAsOf,
		NewsID:                newsID,
		// Degraded mode: NEWS-CTR-001 keeps available_at unknown, so a
		// report-bearing Run must still see its Evidence, explicitly marked
		// unverified rather than silently dropped.
		AvailabilityMode: newscontract.AvailabilityModeDegraded,
	})
	if err != nil {
		return researchapp.EvidenceRecord{}, fmt.Errorf("import Run News evidence %s: %w", newsID, err)
	}
	recorded, err := m.ledger.RecordRunEvidenceRef(ctx, runRef, newsID, imported.EvidenceID, m.now().UTC())
	if err != nil {
		return researchapp.EvidenceRecord{}, err
	}
	if recorded == imported.EvidenceID {
		return m.research.GetEvidence(ctx, researchapp.EvidenceRef{
			EvidenceID: imported.EvidenceID, CallerRef: m.callerRef, PurposeCode: reportProjectionPurpose,
		})
	}
	// A concurrent finalization won the ledger; reuse its Evidence instead of
	// the row this call appended.
	return m.research.GetEvidence(ctx, researchapp.EvidenceRef{
		EvidenceID: recorded, CallerRef: m.callerRef, PurposeCode: reportProjectionPurpose,
	})
}

// runBoundEvidenceQuery binds the materializer's Run to the News read port so an
// import can never read Evidence outside the Run's own association.
type runBoundEvidenceQuery struct {
	materializer *runEvidenceMaterializer
	runRef       string
}

func (q runBoundEvidenceQuery) GetEvidence(ctx context.Context, request newscontract.GetEvidenceRequest) (newscontract.ResearchEvidenceRecord, error) {
	if q.materializer == nil {
		return newscontract.ResearchEvidenceRecord{}, newscontract.ErrEvidenceAssociationUnavailable
	}
	return q.materializer.readEvidence(ctx, q.runRef, request)
}

// runQuantResultSource reads the Quant results a Run produced through the
// existing authorized discovery path; it never queries a Quant repository with
// caller-supplied identity.
type runQuantResultSource struct {
	runs    researchflowbootstrap.RunStageReader
	results quantcontract.GetResultsForRun
}

var _ reportprojector.QuantResultSource = (*runQuantResultSource)(nil)

func (s *runQuantResultSource) ReadResultsForRun(ctx context.Context, runRef string) ([]resultvalidation.QuantResultEnvelope, error) {
	if s == nil || s.runs == nil || s.results == nil || ctx == nil {
		return nil, errors.New("report Quant result source is not configured")
	}
	aggregate, err := s.runs.GetRunStages(ctx, runRef)
	if err != nil {
		return nil, fmt.Errorf("read Researchflow Run stages for report: %w", err)
	}
	if aggregate.RunRef != runRef {
		return nil, researchflowbootstrap.ErrStageOutputIntegrity
	}
	stages := make([]quantcontract.RunStageSnapshot, 0, len(aggregate.Stages))
	for _, stage := range aggregate.Stages {
		stages = append(stages, quantcontract.RunStageSnapshot{
			RunRef: stage.RunRef, Ref: stage.StageRef, Code: stage.StageCode, Status: stage.Status,
			OutputRef:         cloneQuantReadRef(stage.OutputRef),
			QualitySummaryRef: cloneQuantReadRef(stage.QualitySummaryRef),
		})
	}
	envelopes, err := s.results.Execute(ctx, runRef, stages)
	if err != nil {
		return nil, fmt.Errorf("read Run Quant results for report: %w", err)
	}
	return mapQuantEnvelopes(envelopes)
}

func mapQuantEnvelopes(envelopes []quantcontract.ResultEnvelope) ([]resultvalidation.QuantResultEnvelope, error) {
	mapped := make([]resultvalidation.QuantResultEnvelope, 0, len(envelopes))
	for _, envelope := range envelopes {
		systemAsOf, err := time.Parse(time.RFC3339Nano, envelope.SystemAsOf)
		if err != nil {
			return nil, fmt.Errorf("parse Quant result system_as_of: %w", err)
		}
		payload, err := marshalQuantPayload(envelope.Payload)
		if err != nil {
			return nil, err
		}
		mapped = append(mapped, resultvalidation.QuantResultEnvelope{
			SchemaVersion: envelope.SchemaVersion, PayloadSchemaVersion: envelope.PayloadSchemaVersion,
			ResultID: envelope.ResultID, ResultType: envelope.ResultType, Scope: envelope.Scope,
			SecurityID: envelope.SecurityID, SystemAsOf: systemAsOf.UTC(), TradeDate: envelope.TradeDate,
			Period: envelope.Period, AlgorithmVersion: envelope.AlgorithmVersion,
			ParameterFingerprint: envelope.ParameterFingerprint,
			InputSnapshotRefs:    append([]string(nil), envelope.InputSnapshotRefs...),
			QualityStatus:        envelope.QualityStatus, ResultStatus: envelope.ResultStatus,
			AuthorizationRef: envelope.AuthorizationRef, Payload: payload,
		})
	}
	return mapped, nil
}

func marshalQuantPayload(payload quantresult.Payload) (json.RawMessage, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode Quant result payload for report: %w", err)
	}
	if !json.Valid(raw) {
		return nil, errors.New("Quant result payload is not valid JSON")
	}
	return json.RawMessage(raw), nil
}

// reportProjectionMaxOutputTokens bounds the optional explanation so one model
// call can never consume the whole Run deadline.
const reportProjectionMaxOutputTokens = 1024

// researchEvidenceQuery adapts the News single-item read port (Execute) to the
// Research-facing query shape. It deliberately exposes read-only access: the
// Research owner never lists or searches News.
type researchEvidenceQuery struct {
	reader newscontract.EvidenceReader
}

func (q researchEvidenceQuery) GetEvidence(ctx context.Context, request newscontract.GetEvidenceRequest) (newscontract.ResearchEvidenceRecord, error) {
	if q.reader == nil {
		return newscontract.ResearchEvidenceRecord{}, newscontract.ErrEvidenceAuthorizationUnavailable
	}
	return q.reader.Execute(ctx, request)
}

// optionalReportModel keeps a nil Provider out of the dependency struct: a
// non-nil interface holding a nil provider would panic on the first call instead
// of reporting an unconfigured explanation.
type optionalReportModel struct {
	provider llm.Provider
}

func (m optionalReportModel) Generate(ctx context.Context, request llm.ModelRequest) (llm.ModelResponse, error) {
	if m.provider == nil {
		return llm.ModelResponse{}, errors.New("report explanation model is not configured")
	}
	return m.provider.Generate(ctx, request)
}

var _ reportprojector.ModelProvider = optionalReportModel{}

// reportProjectionCallerRef resolves the trusted in-process principal the report
// reads News and Research under: the declared service identity of the News feed
// Stage when one exists, otherwise the Researchflow worker principal.
func reportProjectionCallerRef(declarations []stageport.ModuleCapabilities) string {
	for _, declaration := range declarations {
		for _, capability := range declaration.Stages {
			if capability.Registration.StageCode != newsstagecontract.CollectFeedsStageCode {
				continue
			}
			if capability.ServiceIdentity != nil && capability.ServiceIdentity.PrincipalRef != "" {
				return capability.ServiceIdentity.PrincipalRef
			}
		}
	}
	return "service:researchflow"
}
