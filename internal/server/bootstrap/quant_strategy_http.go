package bootstrap

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"example.com/stock-analysis-flow/internal/platform/observability"
	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
	quantcontract "example.com/stock-analysis-flow/internal/quant/contract"
)

// quantStrategyHTTPHandler 只负责把 Owner 的 HTTP 请求转换为 Quant 策略定义用例。
// 规则校验、版本追加和持久化都由 Quant Application/Repository 完成，Server 不复制领域逻辑。
type quantStrategyHTTPHandler struct {
	authenticator ownerSessionRequestAuthenticator
	cookieName    string
	definitions   quantcontract.StrategyDefinitions
}

type quantStrategyDefinitionResponse struct {
	SchemaVersion     string          `json:"schema_version"`
	StrategyRef       string          `json:"strategy_ref"`
	CurrentVersion    uint64          `json:"current_version,omitempty"`
	Version           uint64          `json:"version,omitempty"`
	CreatedAt         time.Time       `json:"created_at"`
	UpdatedAt         *time.Time      `json:"updated_at,omitempty"`
	Name              string          `json:"name"`
	Description       string          `json:"description"`
	RuleSetVersion    string          `json:"rule_set_version"`
	AlgorithmVersion  string          `json:"algorithm_version"`
	Rules             json.RawMessage `json:"rules"`
	ParameterSchema   json.RawMessage `json:"parameter_schema"`
	DefaultParameters json.RawMessage `json:"default_parameters"`
}

type quantStrategyListResponse struct {
	SchemaVersion string                            `json:"schema_version"`
	Items         []quantStrategyDefinitionResponse `json:"items"`
	NextCursor    *string                           `json:"next_cursor"`
}

type quantStrategyCreateRequest struct {
	SchemaVersion string                           `json:"schema_version"`
	Definition    quantcontract.StrategyDefinition `json:"definition"`
}

type quantStrategyAppendVersionRequest struct {
	SchemaVersion   string                           `json:"schema_version"`
	ExpectedVersion uint64                           `json:"expected_version"`
	Definition      quantcontract.StrategyDefinition `json:"definition"`
}

func newQuantStrategyHTTPHandler(owner *ownerSessionComposition) (http.Handler, error) {
	if owner == nil || owner.authenticator == nil || owner.researchflow == nil ||
		owner.researchflow.strategyDefinitions == nil {
		return nil, errors.New("Owner Session and Quant strategy definitions are required")
	}
	handler := &quantStrategyHTTPHandler{
		authenticator: owner.authenticator,
		cookieName:    owner.cookie.Name,
		definitions:   owner.researchflow.strategyDefinitions,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/owner/quant/strategies", handler.list)
	mux.HandleFunc("POST /api/v1/owner/quant/strategies", handler.create)
	mux.HandleFunc("GET /api/v1/owner/quant/strategies/{strategy_ref}", handler.get)
	mux.HandleFunc("GET /api/v1/owner/quant/strategies/{strategy_ref}/versions/{version}", handler.getVersion)
	mux.HandleFunc("POST /api/v1/owner/quant/strategies/{strategy_ref}/versions", handler.appendVersion)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if len(r.Header.Values("Authorization")) > 0 {
			status, code := http.StatusUnauthorized, "server.session_unauthenticated"
			// Bearer 与 Session Cookie 同时出现时身份来源不明确，必须拒绝请求。
			if _, cookieErr := r.Cookie(handler.cookieName); cookieErr == nil {
				status, code = http.StatusBadRequest, "server.ambiguous_authentication"
			}
			writePublicError(w, r, status, publicError{
				Class: "unauthenticated", Code: code,
				Message: "Quant strategy API requires Owner Session authentication only",
			})
			return
		}
		authenticated, cookie, err := handler.authenticator.Authenticate(r)
		if err != nil {
			if !writePlatformFault(w, r, err) {
				writePublicError(w, r, http.StatusInternalServerError, publicError{
					Class: "internal", Code: "server.session_authentication_failed",
					Message: "authentication is unavailable",
				})
			}
			return
		}
		if authenticated == nil {
			writePublicError(w, r, http.StatusInternalServerError, publicError{
				Class: "internal", Code: "server.session_authentication_failed",
				Message: "authentication is unavailable",
			})
			return
		}
		principal, ok := platformsecurity.PrincipalFromContextValue(authenticated.Context())
		if !ok || principal.Kind != platformsecurity.IdentityOwner ||
			principal.AuthMethod != platformsecurity.AuthMethodOwnerSession || principal.Subject != "owner" {
			writePublicError(w, r, http.StatusForbidden, publicError{
				Class: "forbidden", Code: "server.quant_strategy_owner_session_required",
				Message: "Quant strategy API requires a verified Owner Session",
			})
			return
		}
		if cookie != nil {
			http.SetCookie(w, cookie)
		}
		mux.ServeHTTP(w, authenticated)
	}), nil
}

// list 返回当前 Owner 可使用的策略定义摘要；游标由服务端字段编码，浏览器不拼接 SQL 排序条件。
func (h *quantStrategyHTTPHandler) list(w http.ResponseWriter, r *http.Request) {
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 50 {
			writePublicError(w, r, http.StatusBadRequest, publicError{
				Class: "validation", Code: "quant.strategy_invalid_limit",
				Message: "strategy list limit must be between 1 and 50",
			})
			return
		}
		limit = value
	}
	cursor, err := decodeQuantStrategyCursor(r.URL.Query().Get("cursor"))
	if err != nil {
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "quant.strategy_invalid_cursor",
			Message: "strategy list cursor is invalid",
		})
		return
	}
	items, err := h.definitions.List(r.Context(), cursor, limit)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	next := (*string)(nil)
	if len(items) == limit && len(items) > 0 {
		last := items[len(items)-1]
		value := encodeQuantStrategyCursor(quantcontract.StrategyCursor{
			CreatedAt: last.CreatedAt.UTC(), StrategyRef: last.Ref,
		})
		next = &value
	}
	response := quantStrategyListResponse{
		SchemaVersion: "1.0.0", Items: make([]quantStrategyDefinitionResponse, 0, len(items)),
		NextCursor: next,
	}
	for _, item := range items {
		response.Items = append(response.Items, strategySummaryResponse(item))
	}
	writeQuantStrategyJSON(w, http.StatusOK, response)
}

// create 创建策略的第一个不可变版本；策略引用由 Quant 服务端生成。
func (h *quantStrategyHTTPHandler) create(w http.ResponseWriter, r *http.Request) {
	var input quantStrategyCreateRequest
	if err := decodeOwnerJSON(r, &input); err != nil || input.SchemaVersion != "1.0.0" {
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "quant.strategy_invalid_request",
			Message: "strategy definition request is invalid",
		})
		return
	}
	version, err := h.definitions.Create(r.Context(), input.Definition)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeQuantStrategyJSON(w, http.StatusCreated, strategyVersionResponse(version))
}

func (h *quantStrategyHTTPHandler) get(w http.ResponseWriter, r *http.Request) {
	value, err := h.definitions.Get(r.Context(), r.PathValue("strategy_ref"))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeQuantStrategyJSON(w, http.StatusOK, strategySummaryResponse(value))
}

func (h *quantStrategyHTTPHandler) getVersion(w http.ResponseWriter, r *http.Request) {
	version, err := parseQuantStrategyVersion(r.PathValue("version"))
	if err != nil {
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "quant.strategy_invalid_version",
			Message: "strategy version must be a positive integer",
		})
		return
	}
	value, err := h.definitions.GetVersion(r.Context(), r.PathValue("strategy_ref"), version)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeQuantStrategyJSON(w, http.StatusOK, strategyVersionResponse(value))
}

// appendVersion 通过 expected_version 防止旧页面覆盖新版本；历史版本始终保留。
func (h *quantStrategyHTTPHandler) appendVersion(w http.ResponseWriter, r *http.Request) {
	var input quantStrategyAppendVersionRequest
	if err := decodeOwnerJSON(r, &input); err != nil || input.SchemaVersion != "1.0.0" || input.ExpectedVersion == 0 {
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "quant.strategy_invalid_version_request",
			Message: "expected_version and definition are required",
		})
		return
	}
	value, err := h.definitions.AppendVersion(
		r.Context(), r.PathValue("strategy_ref"), input.ExpectedVersion, input.Definition,
	)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeQuantStrategyJSON(w, http.StatusCreated, strategyVersionResponse(value))
}

func (h *quantStrategyHTTPHandler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, quantcontract.ErrStrategyInvalidDefinition):
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "quant.strategy_invalid_definition",
			Message: "strategy definition does not satisfy the Quant rule contract",
		})
	case errors.Is(err, quantcontract.ErrStrategyInvalidReference):
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "quant.strategy_invalid_reference",
			Message: "strategy reference is invalid",
		})
	case errors.Is(err, quantcontract.ErrStrategyNotFound):
		writePublicError(w, r, http.StatusNotFound, publicError{
			Class: "not_found", Code: "quant.strategy_not_found",
			Message: "Quant strategy was not found",
		})
	case errors.Is(err, quantcontract.ErrStrategyVersionConflict):
		writePublicError(w, r, http.StatusConflict, publicError{
			Class: "conflict", Code: "quant.strategy_version_conflict",
			Message: "strategy changed since the supplied version was read",
		})
	default:
		if !writePlatformFault(w, r, err) {
			slog.Default().Error("Quant 策略定义 HTTP 请求失败",
				"request_id", observability.FromContext(r.Context()),
				"method", r.Method, "path", r.URL.Path, "error", err)
			writePublicError(w, r, http.StatusInternalServerError, publicError{
				Class: "internal", Code: "server.quant_strategy_request_failed",
				Message: "Quant strategy request failed",
			})
		}
	}
}

func strategySummaryResponse(value quantcontract.StrategySummary) quantStrategyDefinitionResponse {
	updated := value.UpdatedAt
	return quantStrategyDefinitionResponse{
		SchemaVersion: "1.0.0", StrategyRef: value.Ref, CurrentVersion: value.CurrentVersion,
		CreatedAt: value.CreatedAt.UTC(), UpdatedAt: &updated,
		Name: value.Name, Description: value.Description,
		RuleSetVersion: value.RuleSetVersion, AlgorithmVersion: value.AlgorithmVersion,
		Rules:             append(json.RawMessage(nil), value.Rules...),
		ParameterSchema:   append(json.RawMessage(nil), value.ParameterSchema...),
		DefaultParameters: append(json.RawMessage(nil), value.DefaultParameters...),
	}
}

func strategyVersionResponse(value quantcontract.StrategyVersion) quantStrategyDefinitionResponse {
	return quantStrategyDefinitionResponse{
		SchemaVersion: "1.0.0", StrategyRef: value.StrategyRef, Version: value.Number, CreatedAt: value.CreatedAt.UTC(),
		Name: value.Name, Description: value.Description,
		RuleSetVersion: value.RuleSetVersion, AlgorithmVersion: value.AlgorithmVersion,
		Rules:             append(json.RawMessage(nil), value.Rules...),
		ParameterSchema:   append(json.RawMessage(nil), value.ParameterSchema...),
		DefaultParameters: append(json.RawMessage(nil), value.DefaultParameters...),
	}
}

func parseQuantStrategyVersion(raw string) (uint64, error) {
	value, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || value == 0 || strconv.FormatUint(value, 10) != raw {
		return 0, errors.New("invalid Quant strategy version")
	}
	return value, nil
}

func encodeQuantStrategyCursor(cursor quantcontract.StrategyCursor) string {
	value := cursor.CreatedAt.UTC().Format(time.RFC3339Nano) + "\n" + cursor.StrategyRef
	return base64.RawURLEncoding.EncodeToString([]byte(value))
}

func decodeQuantStrategyCursor(raw string) (*quantcontract.StrategyCursor, error) {
	if raw == "" {
		return nil, nil
	}
	if len(raw) > 1024 {
		return nil, errors.New("Quant strategy cursor is too long")
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, err
	}
	parts := strings.SplitN(string(decoded), "\n", 2)
	if len(parts) != 2 || strings.TrimSpace(parts[1]) == "" || parts[1] != strings.TrimSpace(parts[1]) {
		return nil, errors.New("Quant strategy cursor payload is invalid")
	}
	createdAt, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil || createdAt.IsZero() {
		return nil, errors.New("Quant strategy cursor timestamp is invalid")
	}
	return &quantcontract.StrategyCursor{CreatedAt: createdAt.UTC(), StrategyRef: parts[1]}, nil
}

func writeQuantStrategyJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
