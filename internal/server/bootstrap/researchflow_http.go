package bootstrap

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	serverconfig "example.com/stock-analysis-flow/internal/server/config"

	"example.com/stock-analysis-flow/internal/platform/observability"
	quantbootstrap "example.com/stock-analysis-flow/internal/quant/bootstrap"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	"example.com/stock-analysis-flow/internal/researchflow/publicdto"
	"example.com/stock-analysis-flow/internal/researchflow/stageport"
)

type researchflowHTTPHandler struct {
	authenticator ownerSessionRequestAuthenticator
	cookieName    string
	composition   *researchflowOwnerComposition
	// resultRead 是阶段 2.3 的结果读取窄端口；由 Owner Session 认证后调用。
	// 生产装配指向 researchflowRunResultReadService，测试可用 stub 验证边界。
	resultRead      researchflowResultReadPort
	stageOutputRead researchflowStageOutputReadPort
	// reportRead 是完整报告读取端口。它与 resultRead 有意分开：一个 Run 可能有
	// 已授权的领域结果，但仍没有完整报告（摘要型模板或报告投影失败）。
	reportRead researchflowGetRunResultUseCase
	listRuns   researchflowListRunsUseCase
}

// researchflowResultReadPort 是 HTTP 层对 Server 结果读取用例的窄端口。
type researchflowResultReadPort interface {
	ReadRunResults(ctx context.Context, runRef string) ([]quantcontract.ResultEnvelope, error)
}

// researchflowResultReadResponse 是阶段 2.3 的结果读取响应。
// 它显式声明 result_ref 语义：这是已授权领域结果的可读投影，不是完整研究报告；
// results 是受限 DTO，不含 Stage Output 内容、Attempt 明细或 RiskDecision 原始结构。
type researchflowResultReadResponse struct {
	SchemaVersion string                       `json:"schema_version"`
	RunRef        string                       `json:"run_ref"`
	ResourceKind  string                       `json:"resource_kind"`
	Results       []researchflowResultReadItem `json:"results"`
}

func newResearchflowHTTPHandler(owner *ownerSessionComposition) (http.Handler, error) {
	if owner == nil || owner.authenticator == nil || owner.researchflow == nil ||
		owner.researchflow.createRun == nil || owner.researchflow.getRun == nil || owner.researchflow.cancelRun == nil {
		return nil, errors.New("Owner Session and Researchflow Run use cases are required")
	}
	// 阶段 2.3 结果读取复用 2.2 已装配的组合根：GetRun 提供资源级授权，
	// Quant Application 的 Run 结果发现用例提供领域结果。若组合根未装配 quant 结果
	// 读取链（例如只配置 News Stage），则结果读取端点不可用，不注册路由。
	var resultRead researchflowResultReadPort
	if owner.researchflow.getRun != nil && owner.researchflow.execution != nil &&
		owner.researchflow.execution.stageOutputReader != nil &&
		owner.researchflow.execution.quantResultsForRun != nil {
		resultRead = &researchflowRunResultReadService{
			runs:   owner.researchflow.getRun,
			reader: owner.researchflow.execution,
		}
	}
	var stageOutputRead researchflowStageOutputReadPort
	if owner.researchflow.getRun != nil && owner.researchflow.execution != nil &&
		owner.researchflow.execution.quantCapabilities != nil &&
		owner.researchflow.execution.stageOutputReader != nil {
		configuredStages := make(map[string]bool)
		for _, stage := range owner.researchflow.execution.quantCapabilities.Declaration().Stages {
			configuredStages[stage.Registration.StageCode] = true
		}
		descriptors := []stageport.OutputRegistryDescriptor{
			quantbootstrap.StrategyEvaluationOutputDescriptor(),
		}
		readers := make(map[string]researchflowStageOutputReadPort, len(descriptors))
		for _, descriptor := range descriptors {
			if len(descriptor.Entries) != 1 {
				continue
			}
			entry := descriptor.Entries[0]
			if !configuredStages[entry.StageCode] {
				continue
			}
			readPort, readErr := newResearchflowRunStageOutputReadService(
				owner.researchflow.getRun, owner.researchflow.execution.stageOutputReader, entry,
			)
			if readErr != nil {
				return nil, fmt.Errorf("create Researchflow %s Stage Output reader: %w", entry.StageCode, readErr)
			}
			if entry.StageCode == "quant.backtest" {
				if owner.researchflow.execution.dailyBarsBacktestAdapter == nil {
					return nil, errors.New("Quant daily backtest historical Snapshot verifier is unavailable")
				}
				service, ok := readPort.(*researchflowRunStageOutputReadService)
				if !ok {
					return nil, errors.New("Quant daily backtest Stage Output reader has an unexpected implementation")
				}
				service.verifyPayload = owner.researchflow.execution.dailyBarsBacktestAdapter.VerifyPersistedDailyBacktestOutput
			}
			readers[entry.StageCode] = readPort
		}
		if configuredStages["quant.backtest"] {
			legacy := quantbootstrap.DailyBacktestOutputLegacyDescriptor()
			current := quantbootstrap.DailyBacktestOutputDescriptor()
			entries := append(append([]stageport.OutputEntry(nil), current.Entries...), legacy.Entries...)
			readPort, readErr := newResearchflowRunStageOutputReadServiceWithEntries(
				owner.researchflow.getRun, owner.researchflow.execution.stageOutputReader, entries,
			)
			if readErr != nil {
				return nil, fmt.Errorf("create Researchflow quant.backtest multi-version Stage Output reader: %w", readErr)
			}
			if owner.researchflow.execution.dailyBarsBacktestAdapter == nil {
				return nil, errors.New("Quant daily backtest historical Snapshot verifier is unavailable")
			}
			service, ok := readPort.(*researchflowRunStageOutputReadService)
			if !ok {
				return nil, errors.New("Quant daily backtest Stage Output reader has an unexpected implementation")
			}
			service.verifyPayload = owner.researchflow.execution.dailyBarsBacktestAdapter.VerifyPersistedDailyBacktestOutput
			readers["quant.backtest"] = readPort
		}
		if len(readers) > 0 {
			stageOutputRead = &researchflowStageOutputReadRouter{readers: readers}
		}
	}
	handler := &researchflowHTTPHandler{
		authenticator:   owner.authenticator,
		cookieName:      owner.cookie.Name,
		composition:     owner.researchflow,
		resultRead:      resultRead,
		stageOutputRead: stageOutputRead,
		reportRead:      owner.researchflow.getRunResult,
		listRuns:        owner.researchflow.listRuns,
	}
	mux := http.NewServeMux()
	if handler.listRuns != nil {
		mux.HandleFunc("GET /api/v1/researchflow/runs", handler.list)
	}
	mux.HandleFunc("POST /api/v1/researchflow/runs", handler.create)
	mux.HandleFunc("GET /api/v1/researchflow/runs/{run_ref}", handler.get)
	mux.HandleFunc("POST /api/v1/researchflow/runs/{run_ref}/cancel", handler.cancel)
	if resultRead != nil {
		mux.HandleFunc("GET /api/v1/researchflow/runs/{run_ref}/results", handler.getResults)
	}
	if stageOutputRead != nil {
		mux.HandleFunc("GET /api/v1/researchflow/runs/{run_ref}/stages/{stage_code}/output", handler.getStageOutput)
	}
	if owner.researchflow.getRunAttempts != nil {
		mux.HandleFunc("GET /api/v1/researchflow/runs/{run_ref}/attempts", handler.getAttempts)
	}
	if handler.reportRead != nil {
		mux.HandleFunc("GET /api/v1/researchflow/runs/{run_ref}/result", handler.getReport)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authenticated, ok := handler.authenticate(w, r)
		if !ok {
			return
		}
		mux.ServeHTTP(w, authenticated)
	}), nil
}

func (h *researchflowHTTPHandler) authenticate(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	return authenticateOwnerSessionRequest(
		w, r, h.authenticator, h.cookieName,
		"Researchflow", "server.researchflow_owner_session_required",
	)
}

type researchflowHistoryItemResponse struct {
	RunRef            string     `json:"run_ref"`
	Status            string     `json:"status"`
	TemplateRef       string     `json:"template_ref"`
	TemplateVersion   string     `json:"template_version"`
	SystemAsOf        time.Time  `json:"system_as_of"`
	CreatedAt         time.Time  `json:"created_at"`
	StartedAt         *time.Time `json:"started_at"`
	FinishedAt        *time.Time `json:"finished_at"`
	ResultAvailable   bool       `json:"result_available"`
	TerminationReason *string    `json:"termination_reason"`
}

type researchflowHistoryResponse struct {
	SchemaVersion string                            `json:"schema_version"`
	Items         []researchflowHistoryItemResponse `json:"items"`
	NextCursor    *string                           `json:"next_cursor"`
}

// list 返回当前 Owner 创建的 Run 历史摘要。
// CallerRef 由 Researchflow Application 从已认证 Session 读取，HTTP 不接收身份参数。
func (h *researchflowHTTPHandler) list(w http.ResponseWriter, r *http.Request) {
	if h.listRuns == nil {
		writePublicError(w, r, http.StatusNotFound, publicError{
			Class: "not_found", Code: "researchflow.run_history_unavailable",
			Message: "Researchflow Run history is not configured",
		})
		return
	}
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 50 {
			writePublicError(w, r, http.StatusBadRequest, publicError{
				Class: "validation", Code: "server.invalid_researchflow_history_limit",
				Message: "Researchflow history limit must be between 1 and 50",
			})
			return
		}
		limit = parsed
	}
	cursor, err := decodeResearchflowHistoryCursor(r.URL.Query().Get("cursor"))
	if err != nil {
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "server.invalid_researchflow_history_cursor",
			Message: "Researchflow history cursor is invalid",
		})
		return
	}
	page, err := h.listRuns.ListRuns(r.Context(), limit, cursor)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	response := researchflowHistoryResponse{
		SchemaVersion: "1.0.0",
		Items:         make([]researchflowHistoryItemResponse, 0, len(page.Items)),
	}
	for _, item := range page.Items {
		response.Items = append(response.Items, researchflowHistoryItemResponse{
			RunRef: item.RunRef, Status: item.Status,
			TemplateRef: item.TemplateRef, TemplateVersion: item.TemplateVersion,
			SystemAsOf: item.SystemAsOf, CreatedAt: item.CreatedAt,
			StartedAt: item.StartedAt, FinishedAt: item.FinishedAt,
			ResultAvailable: item.ResultAvailable, TerminationReason: item.TerminationReason,
		})
	}
	if page.NextCursor != nil {
		encoded := encodeResearchflowHistoryCursor(*page.NextCursor)
		response.NextCursor = &encoded
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(response)
}

// 游标只携带上一页末条记录的排序键，不包含 Owner 身份或任何权限信息。
func encodeResearchflowHistoryCursor(cursor researchflowbootstrap.RunHistoryCursor) string {
	value := cursor.CreatedAt.UTC().Format(time.RFC3339Nano) + "\n" + cursor.RunRef
	return base64.RawURLEncoding.EncodeToString([]byte(value))
}

func decodeResearchflowHistoryCursor(raw string) (*researchflowbootstrap.RunHistoryCursor, error) {
	if raw == "" {
		return nil, nil
	}
	if len(raw) > 1024 {
		return nil, errors.New("Researchflow history cursor is too long")
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, err
	}
	parts := strings.SplitN(string(decoded), "\n", 2)
	if len(parts) != 2 || strings.TrimSpace(parts[1]) == "" ||
		parts[1] != strings.TrimSpace(parts[1]) || strings.ContainsAny(parts[1], "\r\n") || len(parts[1]) > 255 {
		return nil, errors.New("Researchflow history cursor payload is invalid")
	}
	createdAt, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil || createdAt.IsZero() {
		return nil, errors.New("Researchflow history cursor timestamp is invalid")
	}
	return &researchflowbootstrap.RunHistoryCursor{CreatedAt: createdAt.UTC(), RunRef: parts[1]}, nil
}

func (h *researchflowHTTPHandler) create(w http.ResponseWriter, r *http.Request) {
	// 创建入口、输入准备与后续 Run 共用一个绝对预算，避免准备阶段耗时被重置。
	budget := h.composition.runDeadline
	if budget <= 0 {
		budget = serverconfig.DefaultResearchflowRunDeadline
	}
	deadline := time.Now().Add(budget)
	_ = http.NewResponseController(w).SetWriteDeadline(deadline)
	ctx, cancel := context.WithDeadline(r.Context(), deadline)
	defer cancel()
	ctx = researchflowbootstrap.WithRunDeadline(ctx, deadline)
	r = r.WithContext(ctx)

	var request publicdto.CreateRunRequest
	if err := decodeOwnerJSON(r, &request); err != nil {
		if writeRequestBodyTooLarge(w, r, err) {
			return
		}
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "server.invalid_researchflow_create_request",
			Message: "Researchflow CreateRun request is invalid",
		})
		return
	}
	// Quant prepares Stage inputs before CreateRun samples the database SystemAsOf.
	// Ordinary preparation failures are isolated to the affected Stage: the Worker
	// performs the authoritative PIT read and persists its Stage diagnostic. Only
	// request cancellation/deadline prevents Run creation.
	if h.composition.prepareRunInputs != nil {
		if err := h.composition.prepareRunInputs.PrepareRunInputs(r.Context(), request.Parameters); err != nil {
			if errors.Is(err, quantbootstrap.ErrMixedRunTargetSecurity) {
				writePublicError(w, r, http.StatusBadRequest, publicError{
					Class: "validation", Code: "researchflow.mixed_target_security",
					Message: "all Quant stages in one Run must target the same security",
				})
				return
			}
			if ctxErr := r.Context().Err(); ctxErr != nil {
				h.writeError(w, r, fmt.Errorf("prepare Researchflow Run inputs: %w", ctxErr))
				return
			}
			slog.Warn("Researchflow Run input pre-preparation failed; continuing Run creation",
				"template_ref", request.TemplateRef, "error", err)
		}
	}
	result, err := h.composition.createRun.CreateRun(r.Context(), request.ToApplicationCommand())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeAggregate(w, http.StatusOK, researchflowbootstrap.RunReadModel{Run: result.Run, Stages: result.Stages, ResultSummary: result.ResultSummary})
}

func (h *researchflowHTTPHandler) get(w http.ResponseWriter, r *http.Request) {
	result, err := h.composition.getRun.GetRun(r.Context(), r.PathValue("run_ref"))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeAggregate(w, http.StatusOK, researchflowbootstrap.RunReadModel{Run: result.Run, Stages: result.Stages, ResultSummary: result.ResultSummary})
}

// getAttempts 返回指定 Run 的持久化 Attempt 历史。Run 资源级授权由 Researchflow Application 用例完成。
func (h *researchflowHTTPHandler) getAttempts(w http.ResponseWriter, r *http.Request) {
	if h.composition == nil || h.composition.getRunAttempts == nil {
		writePublicError(w, r, http.StatusNotFound, publicError{
			Class: "not_found", Code: "researchflow.attempt_history_unavailable",
			Message: "Researchflow Attempt history read is not configured",
		})
		return
	}
	runRef := r.PathValue("run_ref")
	attempts, err := h.composition.getRunAttempts.GetRunAttempts(r.Context(), runRef)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	response := publicdto.RunAttemptsFromApplication(runRef, attempts)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(response)
}

// getResults 实现阶段 2.3 的正式结果读取路径。
// 身份链：authenticate 中间件已确认 Owner Session；随后由 resultRead 内部的
// GetRun 完成资源级授权，再由领域 Owner 授权读取；HTTP 层只做受限 DTO 投影，
// 不访问任何模块 Repository，也不返回完整报告正文（SRV-CTR-001 冻结边界不变）。
func (h *researchflowHTTPHandler) getResults(w http.ResponseWriter, r *http.Request) {
	if h.resultRead == nil {
		writePublicError(w, r, http.StatusNotFound, publicError{
			Class: "not_found", Code: "researchflow.result_read_unavailable",
			Message: "Researchflow result read is not configured",
		})
		return
	}
	runRef := r.PathValue("run_ref")
	envelopes, err := h.resultRead.ReadRunResults(r.Context(), runRef)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	response := researchflowResultReadResponse{
		SchemaVersion: "1.1.0",
		RunRef:        runRef,
		ResourceKind:  "authorized_domain_results",
		Results:       make([]researchflowResultReadItem, 0, len(envelopes)),
	}
	for _, envelope := range envelopes {
		item, projectErr := projectQuantResultForRead(envelope)
		if projectErr != nil {
			h.writeError(w, r, projectErr)
			return
		}
		response.Results = append(response.Results, item)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(response)
}

type researchflowStageOutputResponse struct {
	SchemaVersion       string          `json:"schema_version"`
	RunRef              string          `json:"run_ref"`
	StageCode           string          `json:"stage_code"`
	OutputType          string          `json:"output_type"`
	OutputSchemaVersion string          `json:"output_schema_version"`
	Payload             json.RawMessage `json:"payload"`
}

// getStageOutput 返回已经持久化的策略评估 Stage Output。
// Owner Session 认证在路由入口完成；服务内部先调用 GetRun 做 Run 归属授权，再读取绑定的 Stage Output。
func (h *researchflowHTTPHandler) getStageOutput(w http.ResponseWriter, r *http.Request) {
	if h.stageOutputRead == nil {
		writePublicError(w, r, http.StatusNotFound, publicError{
			Class: "not_found", Code: "researchflow.stage_output_read_unavailable",
			Message: "Researchflow Stage Output read is not configured",
		})
		return
	}
	record, err := h.stageOutputRead.ReadStageOutput(r.Context(), r.PathValue("run_ref"), r.PathValue("stage_code"))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	response := researchflowStageOutputResponse{
		SchemaVersion: "1.1.0", RunRef: record.RunRef, StageCode: record.StageCode,
		OutputType: record.OutputType, OutputSchemaVersion: record.SchemaVersion, Payload: record.Payload,
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(response)
}

// researchflowReportResponse wraps the persisted RunResult verbatim. The report
// body is never re-serialized from a Go struct: the frozen RunResult schema stays
// the single authority for its content.
type researchflowReportResponse struct {
	SchemaVersion       string          `json:"schema_version"`
	RunRef              string          `json:"run_ref"`
	ResultRef           string          `json:"result_ref"`
	ResultSchemaVersion string          `json:"result_schema_version"`
	Report              json.RawMessage `json:"report"`
}

// getReport serves the authorized complete report of one Run. Authorization is
// decided inside GetRunResult (Run ownership/grant), never by the HTTP layer.
func (h *researchflowHTTPHandler) getReport(w http.ResponseWriter, r *http.Request) {
	if h.reportRead == nil {
		writePublicError(w, r, http.StatusNotFound, publicError{
			Class: "not_found", Code: "researchflow.report_read_unavailable",
			Message: "Researchflow report read is not configured",
		})
		return
	}
	runRef := r.PathValue("run_ref")
	record, err := h.reportRead.GetRunResult(r.Context(), runRef)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	response := researchflowReportResponse{
		SchemaVersion:       "1.0.0",
		RunRef:              record.RunRef,
		ResultRef:           record.ResultRef,
		ResultSchemaVersion: record.SchemaVersion,
		Report:              record.Payload,
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(response)
}

func (h *researchflowHTTPHandler) cancel(w http.ResponseWriter, r *http.Request) {
	if r.Body != nil {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			if writeRequestBodyTooLarge(w, r, err) {
				return
			}
			writePublicError(w, r, http.StatusBadRequest, publicError{
				Class: "validation", Code: "server.invalid_researchflow_cancel_request",
				Message: "Researchflow cancellation does not accept a request body",
			})
			return
		}
		if len(strings.TrimSpace(string(body))) != 0 {
			writePublicError(w, r, http.StatusBadRequest, publicError{
				Class: "validation", Code: "server.invalid_researchflow_cancel_request",
				Message: "Researchflow cancellation does not accept a request body",
			})
			return
		}
	}
	result, err := h.composition.cancelRun.CancelRun(r.Context(), r.PathValue("run_ref"))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeAggregate(w, http.StatusOK, researchflowbootstrap.RunReadModel{Run: result.Run, Stages: result.Stages, ResultSummary: result.ResultSummary})
}

func (h *researchflowHTTPHandler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, errResearchflowStageOutputReadUnavailable):
		writePublicError(w, r, http.StatusServiceUnavailable, publicError{
			Class: "unavailable", Code: "server.researchflow_stage_output_read_unavailable",
			Message: "Researchflow Stage Output read is temporarily unavailable",
		})
	case errors.Is(err, errResearchflowStageOutputNotReady):
		writePublicError(w, r, http.StatusNotFound, publicError{
			Class: "not_found", Code: "researchflow.stage_output_not_ready",
			Message: "Researchflow Stage Output is not ready",
		})
	case errors.Is(err, errResearchflowStageOutputNotExposed):
		writePublicError(w, r, http.StatusNotFound, publicError{
			Class: "not_found", Code: "researchflow.stage_output_not_found",
			Message: "Researchflow Stage Output was not found",
		})
	case errors.Is(err, researchflowbootstrap.ErrStageOutputIntegrity):
		writePublicError(w, r, http.StatusInternalServerError, publicError{
			Class: "internal", Code: "server.researchflow_stage_output_integrity_failed",
			Message: "Researchflow Stage Output integrity check failed",
		})
	case errors.Is(err, errResearchflowResultReadUnavailable):
		writePublicError(w, r, http.StatusServiceUnavailable, publicError{
			Class: "unavailable", Code: "server.researchflow_result_read_unavailable",
			Message: "Researchflow result read is temporarily unavailable",
		})
	case errors.Is(err, errResearchflowResultTypeNotExposed):
		writePublicError(w, r, http.StatusInternalServerError, publicError{
			Class: "internal", Code: "server.researchflow_result_type_not_exposed",
			Message: "Researchflow result type is not available for public read",
		})
	case errors.Is(err, researchflowbootstrap.ErrUnauthenticated):
		writePublicError(w, r, http.StatusUnauthorized, publicError{
			Class: "unauthenticated", Code: "server.session_unauthenticated",
			Message: "authentication required",
		})
	case errors.Is(err, researchflowbootstrap.ErrRunAccessDenied):
		writePublicError(w, r, http.StatusForbidden, publicError{
			Class: "forbidden", Code: "researchflow.run_access_denied",
			Message: "Researchflow Run access is denied",
		})
	case errors.Is(err, researchflowbootstrap.ErrInvalidCommand):
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "researchflow.invalid_run_command",
			Message: "Researchflow Run request is invalid",
		})
	case errors.Is(err, researchflowbootstrap.ErrIdempotencyConflict):
		writePublicError(w, r, http.StatusConflict, publicError{
			Class: "conflict", Code: "researchflow.idempotency_conflict",
			Message: "idempotency key was already used for a different request",
		})
	case errors.Is(err, researchflowbootstrap.ErrRunVersionConflict),
		errors.Is(err, researchflowbootstrap.ErrRunCancellationDenied),
		errors.Is(err, researchflowbootstrap.ErrRunAlreadyTerminal),
		errors.Is(err, researchflowbootstrap.ErrRunCancellationUnavailable):
		writePublicError(w, r, http.StatusConflict, publicError{
			Class: "conflict", Code: "researchflow.run_state_conflict",
			Message: "Researchflow Run cannot be changed in its current state",
		})
	case errors.Is(err, researchflowbootstrap.ErrRunResultNotFound):
		writePublicError(w, r, http.StatusNotFound, publicError{
			Class: "not_found", Code: "researchflow.run_result_not_found",
			Message: "Researchflow Run has no complete report",
		})
	case errors.Is(err, researchflowbootstrap.ErrRunNotFound):
		writePublicError(w, r, http.StatusNotFound, publicError{
			Class: "not_found", Code: "researchflow.run_not_found",
			Message: "Researchflow Run was not found",
		})
	default:
		if !writePlatformFault(w, r, err) {
			logger := slog.Default()
			requestID := ""
			method, path := "", ""
			if r != nil {
				requestID = observability.FromContext(r.Context())
				method = r.Method
				if r.URL != nil {
					path = r.URL.Path
				}
			}
			logger.Error("Researchflow HTTP 请求失败",
				"request_id", requestID,
				"method", method,
				"path", path,
				"error", err,
			)
			writePublicError(w, r, http.StatusInternalServerError, publicError{
				Class: "internal", Code: "server.researchflow_request_failed",
				Message: "Researchflow request failed",
			})
		}
	}
}

func (h *researchflowHTTPHandler) writeAggregate(
	w http.ResponseWriter,
	status int,
	aggregate researchflowbootstrap.RunReadModel,
) {
	response := publicdto.RunAggregateFromApplication(aggregate)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(response)
}
