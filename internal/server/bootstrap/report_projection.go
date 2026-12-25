package bootstrap

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	newscontract "example.com/stock-analysis-flow/internal/news/contract"
	newsstagecontract "example.com/stock-analysis-flow/internal/news/stagecontract"
	platformtime "example.com/stock-analysis-flow/internal/platform/time"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
	researchapp "example.com/stock-analysis-flow/internal/research/application"
	researchbootstrap "example.com/stock-analysis-flow/internal/research/bootstrap"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

// reportProjectionPurpose is the Research purpose code used for every
// report-time Evidence read and conclusion. It is a trusted in-process constant,
// never derived from HTTP input.
// reportProjectionPurpose is the Research purpose code used for every
// report-time Evidence read and conclusion. It is a trusted in-process constant,
// never derived from HTTP input, and is validated by the Research owner.
const reportProjectionPurpose = "research_analysis"

// runEvidenceMaterializer turns the News identities a Run actually produced into
// Research Evidence, exactly once per (Run, News identity).
type runEvidenceMaterializer struct {
	identities    newscontract.RunEvidenceAssociationVerifier
	readEvidence  func(context.Context, string, newscontract.GetEvidenceRequest) (newscontract.ResearchEvidenceRecord, error)
	research      researchbootstrap.Service
	ledger        researchflowbootstrap.RunEvidenceLedger
	callerRef     string
	systemAsOf    func(context.Context, string) (time.Time, error)
	publishedAtTo func(context.Context, string) (time.Time, error)
	now           func() time.Time
}

// ReadEvidenceForRun returns the Research Evidence records bound to this Run.
// The identity set comes only from the Run's persisted Stage outputs; the ledger
// keeps a retried finalization from importing duplicate Evidence rows.
func (m *runEvidenceMaterializer) ReadEvidence(ctx context.Context, runRef string) (researchflowbootstrap.ReportEvidenceInput, error) {
	if m == nil || m.identities == nil || m.readEvidence == nil || m.research == nil || m.ledger == nil || ctx == nil {
		return researchflowbootstrap.ReportEvidenceInput{}, errors.New("report Evidence materialization is not configured")
	}
	newsIDs, err := m.identities.ListEvidenceIdentities(ctx, runRef)
	if err != nil {
		return researchflowbootstrap.ReportEvidenceInput{}, fmt.Errorf("list Run News evidence identities: %w", err)
	}
	input := researchflowbootstrap.ReportEvidenceInput{
		Records:        make([]researchapp.EvidenceRecord, 0, len(newsIDs)),
		Contents:       make([]researchflowbootstrap.ReportEvidenceContent, 0, len(newsIDs)),
		DegradeReasons: make([]string, 0),
	}
	if len(newsIDs) == 0 {
		return input, nil
	}
	if m.publishedAtTo == nil {
		input.DegradeReasons = append(input.DegradeReasons, "news_evidence_trade_date_cutoff_unavailable")
		return input, nil
	}
	publishedAtTo, cutoffErr := m.publishedAtTo(ctx, runRef)
	if cutoffErr != nil || publishedAtTo.IsZero() || publishedAtTo.Location() != time.UTC {
		// 无法确定研究日期时，宁可不导入新闻，也不能按当前系统时间放宽历史边界。
		input.DegradeReasons = append(input.DegradeReasons, "news_evidence_trade_date_cutoff_unavailable")
		return input, nil
	}
	for _, newsID := range newsIDs {
		record, err := m.evidenceFor(ctx, runRef, newsID, publishedAtTo)
		if errors.Is(err, newscontract.ErrEvidencePITNotFound) {
			// News Feed runs after Run.SystemAsOf is fixed. Newly observed items
			// are not historical facts at that cutoff; omit only this item.
			input.DegradeReasons = append(input.DegradeReasons, "news_evidence_not_pit_visible")
			continue
		}
		if errors.Is(err, newscontract.ErrEvidenceAuthorizationDenied) {
			// Current News policy may deny this optional report input. Keep the
			// Run usable, but record that the News item was not authorized.
			input.DegradeReasons = append(input.DegradeReasons, "news_evidence_not_authorized")
			continue
		}
		if err != nil {
			return researchflowbootstrap.ReportEvidenceInput{}, err
		}
		content, contentErr := m.readReportContent(ctx, runRef, newsID, record, publishedAtTo)
		if errors.Is(contentErr, newscontract.ErrEvidencePITNotFound) {
			input.DegradeReasons = append(input.DegradeReasons, "news_evidence_content_not_pit_visible")
			continue
		}
		if errors.Is(contentErr, newscontract.ErrEvidenceAuthorizationDenied) {
			input.DegradeReasons = append(input.DegradeReasons, "news_evidence_content_not_authorized")
			continue
		}
		if contentErr != nil {
			return researchflowbootstrap.ReportEvidenceInput{}, contentErr
		}
		input.Records = append(input.Records, record)
		excerpt := ""
		if content.ContentExcerpt != nil {
			excerpt = strings.TrimSpace(*content.ContentExcerpt)
		}
		if excerpt == "" {
			input.DegradeReasons = append(input.DegradeReasons, "news_evidence_content_unavailable")
		}
		input.Contents = append(input.Contents, researchflowbootstrap.ReportEvidenceContent{
			EvidenceID: record.EvidenceID, NewsID: content.NewsID, VersionID: content.VersionID,
			SourceRef:              content.SourceRef,
			CanonicalURL:           content.CanonicalURL,
			Title:                  pointerReportText(content.Title),
			DiscoveryProvider:      pointerReportText(content.ProviderRef),
			PublisherName:          pointerReportText(content.PublisherName),
			PublisherDomain:        pointerReportText(content.PublisherDomain),
			NewsContentFingerprint: content.ContentFingerprint,
			ContentLevel:           string(content.ContentLevel), ContentExcerpt: excerpt,
			PublishedAt:      cloneReportProjectionTime(content.PublishedAt),
			PublishedDate:    content.PublishedDate,
			SystemObservedAt: content.SystemObservedAt, SystemAsOf: content.SystemAsOf,
			QualityStatus: string(content.QualityStatus),
		})
	}
	sort.Slice(input.Records, func(i, j int) bool { return input.Records[i].EvidenceID < input.Records[j].EvidenceID })
	sort.Slice(input.Contents, func(i, j int) bool { return input.Contents[i].EvidenceID < input.Contents[j].EvidenceID })
	return input, nil
}

func (m *runEvidenceMaterializer) evidenceFor(ctx context.Context, runRef, newsID string, publishedAtTo time.Time) (researchapp.EvidenceRecord, error) {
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
		record, readErr := m.research.GetEvidence(ctx, researchapp.EvidenceRef{
			EvidenceID: existing, CallerRef: m.callerRef, PurposeCode: reportProjectionPurpose,
		})
		if readErr != nil {
			return researchapp.EvidenceRecord{}, readErr
		}
		if !reportProjectionPublicationBeforeCutoff(record.PublishedAt, record.PublishedDate, publishedAtTo) {
			// 重用旧 Ledger 记录时也要复核研究日期，不能让旧的越界版本绕过新截止规则。
			return researchapp.EvidenceRecord{}, newscontract.ErrEvidencePITNotFound
		}
		return record, nil
	}
	importer, err := researchbootstrap.NewEvidenceImporter(
		runBoundEvidenceQuery{materializer: m, runRef: runRef, publishedAtTo: publishedAtTo}, m.research,
	)
	if err != nil {
		return researchapp.EvidenceRecord{}, fmt.Errorf("create report Evidence importer: %w", err)
	}
	imported, err := importer.ImportEvidence(ctx, researchbootstrap.EvidenceImportRequest{
		CallerRef: m.callerRef, PurposeCode: reportProjectionPurpose,
		RequestedContentLevel: string(newscontract.EvidenceContentSummary),
		SystemAsOf:            systemAsOf,
		PublishedAtTo:         &publishedAtTo,
		NewsID:                newsID,
		// 只有 News 的 PublishedAt 不晚于 Run 截止点时，才允许导入 Research。
		// 未证明的新闻由上面的 ErrEvidencePITNotFound 分支省略，不进入 Context/Claim。
		IdempotencyKey: fmt.Sprintf("researchflow:run-evidence:%q:%q:%q:%q:strict",
			runRef, newsID, systemAsOf.UTC().Format(time.RFC3339Nano),
			string(newscontract.EvidenceContentSummary)),
	})
	if err != nil {
		return researchapp.EvidenceRecord{}, fmt.Errorf("import Run News evidence %s: %w", newsID, err)
	}
	recorded, err := m.ledger.RecordRunEvidenceRef(ctx, runRef, newsID, imported.EvidenceID, m.now().UTC())
	if err != nil {
		return researchapp.EvidenceRecord{}, err
	}
	if recorded == imported.EvidenceID {
		record, readErr := m.research.GetEvidence(ctx, researchapp.EvidenceRef{
			EvidenceID: imported.EvidenceID, CallerRef: m.callerRef, PurposeCode: reportProjectionPurpose,
		})
		if readErr != nil {
			return researchapp.EvidenceRecord{}, readErr
		}
		if !reportProjectionPublicationBeforeCutoff(record.PublishedAt, record.PublishedDate, publishedAtTo) {
			return researchapp.EvidenceRecord{}, newscontract.ErrEvidencePITNotFound
		}
		return record, nil
	}
	// A concurrent finalization won the ledger; reuse its Evidence instead of
	// the row this call appended, but still enforce the same TradeDate cutoff.
	record, readErr := m.research.GetEvidence(ctx, researchapp.EvidenceRef{
		EvidenceID: recorded, CallerRef: m.callerRef, PurposeCode: reportProjectionPurpose,
	})
	if readErr != nil {
		return researchapp.EvidenceRecord{}, readErr
	}
	if !reportProjectionPublicationBeforeCutoff(record.PublishedAt, record.PublishedDate, publishedAtTo) {
		return researchapp.EvidenceRecord{}, newscontract.ErrEvidencePITNotFound
	}
	return record, nil
}

func (m *runEvidenceMaterializer) readReportContent(
	ctx context.Context, runRef, newsID string, record researchapp.EvidenceRecord, publishedAtTo time.Time,
) (newscontract.ResearchEvidenceRecord, error) {
	if record.SourceOwner != "news" || record.SourceLocator == nil || record.SourceVersion == nil ||
		*record.SourceLocator != newsID || record.SystemAsOf.IsZero() {
		return newscontract.ResearchEvidenceRecord{}, errors.New("Research Evidence cannot be bound to its News source")
	}
	value, err := m.readEvidence(ctx, runRef, newscontract.GetEvidenceRequest{
		CallerRef: m.callerRef, PurposeCode: newscontract.EvidencePurposeCode(reportProjectionPurpose),
		RequestedContentLevel: newscontract.EvidenceContentSummary, SystemAsOf: record.SystemAsOf,
		PublishedAtTo: &publishedAtTo,
		NewsID:        newsID, VersionID: *record.SourceVersion,
	})
	if err != nil {
		return newscontract.ResearchEvidenceRecord{}, err
	}
	if value.NewsID != newsID || value.VersionID != *record.SourceVersion ||
		value.SourceRef != record.SourceRef ||
		len(value.ContentFingerprint) != 64 || strings.ToLower(value.ContentFingerprint) != value.ContentFingerprint ||
		!validReportNewsFingerprint(value.ContentFingerprint) ||
		string(value.ContentLevel) != record.ContentLevel ||
		!value.SystemAsOf.Equal(record.SystemAsOf) ||
		!value.SystemObservedAt.Equal(record.SystemObservedAt) ||
		!sameReportProjectionTime(value.PublishedAt, record.PublishedAt) || value.PublishedDate != record.PublishedDate {
		return newscontract.ResearchEvidenceRecord{}, fmt.Errorf("authorized News content does not match Research Evidence %q", record.EvidenceID)
	}
	return value, nil
}

func validReportNewsFingerprint(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32
}

func reportProjectionPublicationBeforeCutoff(publishedAt *time.Time, publishedDate string, cutoff time.Time) bool {
	if publishedAt != nil {
		return publishedDate == "" && !publishedAt.After(cutoff)
	}
	if publishedDate == "" {
		return false
	}
	parsed, err := time.Parse("2006-01-02", publishedDate)
	if err != nil || parsed.Format("2006-01-02") != publishedDate {
		return false
	}
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		location = time.FixedZone("Asia/Shanghai", 8*60*60)
	}
	return publishedDate < cutoff.In(location).Format("2006-01-02")
}

func sameReportProjectionTime(left, right *time.Time) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return left.Equal(*right)
}

func cloneReportProjectionTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copy := value.UTC()
	return &copy
}

// runBoundEvidenceQuery binds the materializer's Run to the News read port so an
// import can never read Evidence outside the Run's own association.
type runBoundEvidenceQuery struct {
	materializer  *runEvidenceMaterializer
	runRef        string
	publishedAtTo time.Time
}

func (q runBoundEvidenceQuery) GetEvidence(ctx context.Context, request newscontract.GetEvidenceRequest) (newscontract.ResearchEvidenceRecord, error) {
	if q.materializer == nil {
		return newscontract.ResearchEvidenceRecord{}, newscontract.ErrEvidenceAssociationUnavailable
	}
	request.PublishedAtTo = &q.publishedAtTo
	return q.materializer.readEvidence(ctx, q.runRef, request)
}

// runQuantResultSource reads the Quant results a Run produced through the
// existing authorized discovery path; it never queries a Quant repository with
// caller-supplied identity.
type runQuantResultSource struct {
	results quantcontract.GetResultsForRun
}

func (s *runQuantResultSource) ReadQuantResults(ctx context.Context, runRef string) ([]researchflowbootstrap.ReportQuantResult, error) {
	if s == nil || s.results == nil || ctx == nil {
		return nil, errors.New("report Quant result source is not configured")
	}
	// Stage 列表由 Quant GetResultsForRun 自己从 Researchflow 持久化读取。
	// Server 不再把 Stage 快照传入结果发现用例，避免未来调用方误传伪造或不完整的 Stage 集合。
	envelopes, err := s.results.Execute(ctx, runRef)
	if err != nil {
		return nil, fmt.Errorf("read Run Quant results for report: %w", err)
	}
	return mapQuantEnvelopes(envelopes)
}

// reportProjectionInputs binds the two Run-scoped sources the projector needs.
type reportProjectionInputs struct {
	evidence *runEvidenceMaterializer
	quant    *runQuantResultSource
}

func (i reportProjectionInputs) ReadEvidence(ctx context.Context, runRef string) (researchflowbootstrap.ReportEvidenceInput, error) {
	return i.evidence.ReadEvidence(ctx, runRef)
}

func (i reportProjectionInputs) ReadQuantResults(ctx context.Context, runRef string) ([]researchflowbootstrap.ReportQuantResult, error) {
	return i.quant.ReadQuantResults(ctx, runRef)
}

func mapQuantEnvelopes(envelopes []quantcontract.ResultEnvelope) ([]researchflowbootstrap.ReportQuantResult, error) {
	mapped := make([]researchflowbootstrap.ReportQuantResult, 0, len(envelopes))
	for _, envelope := range envelopes {
		systemAsOf, err := time.Parse(time.RFC3339Nano, envelope.SystemAsOf)
		if err != nil {
			return nil, fmt.Errorf("parse Quant result system_as_of: %w", err)
		}
		payload, err := marshalQuantPayload(envelope.Payload)
		if err != nil {
			return nil, err
		}
		// 保留 nil 与空数组的区别，避免把“字段缺失”误写成“明确没有引用”。
		// 后续 Researchflow 会据此执行严格校验，不能在映射层改变上游语义。
		var inputSnapshotRefs []string
		if envelope.InputSnapshotRefs != nil {
			inputSnapshotRefs = append([]string{}, envelope.InputSnapshotRefs...)
		}
		mapped = append(mapped, researchflowbootstrap.ReportQuantResult{
			SchemaVersion: envelope.SchemaVersion, PayloadSchemaVersion: envelope.PayloadSchemaVersion,
			ResultID: envelope.ResultID, ResultType: envelope.ResultType, Scope: envelope.Scope,
			SecurityID: envelope.SecurityID, SystemAsOf: systemAsOf.UTC(), TradeDate: envelope.TradeDate,
			Period: envelope.Period, AlgorithmVersion: envelope.AlgorithmVersion,
			ParameterFingerprint: envelope.ParameterFingerprint,
			InputSnapshotRefs:    inputSnapshotRefs,
			QualityStatus:        envelope.QualityStatus, ResultStatus: envelope.ResultStatus,
			AuthorizationRef: envelope.AuthorizationRef, Payload: payload,
		})
	}
	return mapped, nil
}

func marshalQuantPayload(payload any) (json.RawMessage, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode Quant result payload for report: %w", err)
	}
	if !json.Valid(raw) {
		return nil, errors.New("Quant result payload is not valid JSON")
	}
	return json.RawMessage(raw), nil
}

// reportProjectionMaxOutputTokens leaves enough room for the report's six sections
// while keeping the optional explanation bounded.
const reportProjectionMaxOutputTokens = 2048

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

// reportProjectionCallerRef resolves the trusted in-process principal the report
// reads News and Research under: the declared service identity of the News feed
// Stage when one exists, otherwise the Researchflow worker principal.
func reportProjectionCallerRef(declarations []stageport.ModuleCapabilities) string {
	for _, declaration := range declarations {
		for _, capability := range declaration.Stages {
			if capability.Registration.StageCode != newsstagecontract.PrepareEvidenceStageCode {
				continue
			}
			if capability.ServiceIdentity != nil && capability.ServiceIdentity.PrincipalRef != "" {
				return capability.ServiceIdentity.PrincipalRef
			}
		}
	}
	return "service:researchflow"
}

func reportNewsPublishedAtCutoff(results []researchflowbootstrap.ReportQuantResult) (time.Time, error) {
	// 报告研究日期以 Risk Stage 的 trade_date 为准。
	// SMA、Factor、Trend 的 trade_date 是各自行情窗口的最后交易日，可能早于 Risk 评估日；
	// 把所有 Quant 结果的日期强行要求一致，会错误地阻止正常的历史报告导入新闻证据。
	riskTradeDate := ""
	riskCount := 0
	for _, result := range results {
		if result.ResultType != "risk" {
			continue
		}
		riskCount++
		if riskCount > 1 {
			return time.Time{}, errors.New("Run Quant results contain multiple Risk results")
		}
		riskTradeDate = strings.TrimSpace(result.TradeDate)
	}
	if riskCount != 1 {
		return time.Time{}, errors.New("Run Quant results do not contain exactly one Risk result")
	}
	if riskTradeDate == "" {
		return time.Time{}, errors.New("Run Risk result does not contain TradeDate")
	}
	return platformtime.EndOfDayUTC(riskTradeDate, "Asia/Shanghai")
}

func pointerReportText(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}
