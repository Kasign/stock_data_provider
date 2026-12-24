package stockqa

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// QuestionTurn 是一次问股提交后持久化的用户消息和助手消息。
type QuestionTurn struct {
	UserMessage      Message
	AssistantMessage Message
}

// QuestionApplication 将问股准备、受控读取、回答生成和消息持久化串成一个服务端用例。
// 浏览器只能提交问题文本，不能分别伪造 user/assistant 消息。
type QuestionApplication struct {
	repository      ConversationRepository
	interpreter     QuestionInterpreter
	securitySearch  SecuritySearchReader
	timeSource      TimeSource
	quote           *QuoteApplication
	dailyBars       *DailyBarsApplication
	answerGenerator QuestionAnswerGenerator
}

// NewQuestionApplication 创建完整问股用例；各项能力均由 Server 组合根注入。
func NewQuestionApplication(
	repository ConversationRepository,
	interpreter QuestionInterpreter,
	securitySearch SecuritySearchReader,
	timeSource TimeSource,
	quote *QuoteApplication,
	dailyBars *DailyBarsApplication,
	answerGenerator QuestionAnswerGenerator,
) (*QuestionApplication, error) {
	if repository == nil {
		return nil, errors.New("问股应用缺少会话 Repository")
	}
	return &QuestionApplication{
		repository: repository, interpreter: interpreter, securitySearch: securitySearch,
		timeSource: timeSource, quote: quote, dailyBars: dailyBars,
		answerGenerator: answerGenerator,
	}, nil
}

// Ask 先持久化用户消息，再执行问股流程；任何业务失败都会尽量保存一条 failed 助手消息。
func (a *QuestionApplication) Ask(
	ctx context.Context,
	ownerSubject string,
	conversationID string,
	question string,
) (QuestionTurn, error) {
	if a == nil || a.repository == nil {
		return QuestionTurn{}, errors.New("问股应用未装配")
	}
	if ctx == nil {
		return QuestionTurn{}, errors.New("问股请求 context 不能为空")
	}
	if err := ctx.Err(); err != nil {
		return QuestionTurn{}, err
	}
	ownerSubject = strings.TrimSpace(ownerSubject)
	conversationID = strings.TrimSpace(conversationID)
	if ownerSubject == "" || conversationID == "" {
		return QuestionTurn{}, errors.New("问股会话身份不能为空")
	}
	if err := ValidateQuestion(Question{Text: question}); err != nil {
		return QuestionTurn{}, err
	}
	if _, err := a.repository.GetConversation(ctx, ownerSubject, conversationID); err != nil {
		return QuestionTurn{}, err
	}

	userID, err := newQuestionMessageID()
	if err != nil {
		return QuestionTurn{}, fmt.Errorf("生成问股用户消息 ID 失败: %w", err)
	}
	assistantID, err := newQuestionMessageID()
	if err != nil {
		return QuestionTurn{}, fmt.Errorf("生成问股助手消息 ID 失败: %w", err)
	}
	// 先读取本轮开始前的历史快照，再追加当前问题，避免同一会话的并发提问互相混入上下文。
	// 即使读取历史失败，后面仍会先保存用户问题，再把失败原因作为助手消息持久化。
	recentMessages, historyErr := a.repository.ListRecentMessages(ctx, ownerSubject, conversationID, 8)

	now := time.Now().UTC()
	userMessage, err := a.repository.AppendMessage(ctx, Message{
		ID: userID, ConversationID: conversationID, OwnerSubject: ownerSubject,
		Role: "user", Status: "complete", Content: strings.TrimSpace(question),
		Metadata: json.RawMessage(`{"kind":"question"}`), CreatedAt: now,
	})
	if err != nil {
		return QuestionTurn{}, fmt.Errorf("保存问股用户消息失败: %w", err)
	}
	if historyErr != nil {
		return a.persistFailedTurn(ctx, ownerSubject, conversationID, userMessage, assistantID,
			"读取问股历史上下文失败，请稍后重试。", "context_read", PreparedQuestion{}, historyErr)
	}
	contextualQuestion := buildQuestionWithRecentContext(question, recentMessages, userMessage.ID)

	prepared, prepareErr := PrepareQuestion(
		ctx, Question{Text: contextualQuestion}, a.interpreter, a.securitySearch, a.timeSource,
	)
	if prepareErr != nil {
		return a.persistFailedTurn(ctx, ownerSubject, conversationID, userMessage, assistantID,
			"问题准备失败，请稍后重试。", "preparation", prepared, prepareErr)
	}
	if prepared.Status != PreparationReady {
		metadata, metadataErr := marshalQuestionTurnMetadata(questionTurnMetadata{
			PreparationStatus:  prepared.Status,
			Plan:               prepared.Plan,
			SecurityResolution: prepared.SecurityResolution,
		})
		if metadataErr != nil {
			return a.persistFailedTurn(ctx, ownerSubject, conversationID, userMessage, assistantID,
				"问题处理失败，请稍后重试。", "metadata", prepared, metadataErr)
		}
		assistant, appendErr := a.appendAssistantMessage(ctx, Message{
			ID: assistantID, ConversationID: conversationID, OwnerSubject: ownerSubject,
			Role: "assistant", Status: "complete", Content: prepared.Message,
			Metadata: metadata, CreatedAt: time.Now().UTC(),
		})
		if appendErr != nil {
			return QuestionTurn{}, fmt.Errorf("保存问股澄清消息失败: %w", appendErr)
		}
		return QuestionTurn{UserMessage: userMessage, AssistantMessage: assistant}, nil
	}

	data, readErr := ReadPreparedQuestion(ctx, prepared, a.quote, a.dailyBars)
	if readErr != nil {
		return a.persistFailedTurn(ctx, ownerSubject, conversationID, userMessage, assistantID,
			"读取问股所需数据失败，请稍后重试。", "data_read", prepared, readErr)
	}
	if a.answerGenerator == nil {
		return a.persistFailedTurn(ctx, ownerSubject, conversationID, userMessage, assistantID,
			"问股回答服务未配置，请检查模型配置。", "answer_generation", prepared, errors.New("问股回答生成器未装配"))
	}
	answer, answerErr := a.answerGenerator.Generate(ctx, contextualQuestion, data)
	if answerErr != nil {
		return a.persistFailedTurn(ctx, ownerSubject, conversationID, userMessage, assistantID,
			"本轮回答生成失败，请稍后重试。", "answer_generation", prepared, answerErr)
	}
	evidenceSummary, evidenceErr := marshalQuestionEvidenceSummary(data)
	if evidenceErr != nil {
		return a.persistFailedTurn(ctx, ownerSubject, conversationID, userMessage, assistantID,
			"保存问股证据摘要失败，请稍后重试。", "metadata", prepared, evidenceErr)
	}
	metadata, metadataErr := marshalQuestionTurnMetadata(questionTurnMetadata{
		PreparationStatus:  prepared.Status,
		Plan:               prepared.Plan,
		SecurityResolution: prepared.SecurityResolution,
		EvidenceSummary:    evidenceSummary,
		ProviderID:         answer.ProviderID,
		ModelRequested:     answer.ModelRequested,
		ModelActual:        answer.ModelActual,
		ModelVersion:       answer.ModelVersion,
		RequestID:          answer.RequestID,
		ResponseID:         answer.ResponseID,
		ModelStartedAt:     answer.StartedAt,
		ModelFinishedAt:    answer.FinishedAt,
		ModelDurationMS:    answer.DurationMS,
	})
	if metadataErr != nil {
		return a.persistFailedTurn(ctx, ownerSubject, conversationID, userMessage, assistantID,
			"保存问股回答信息失败，请稍后重试。", "metadata", prepared, metadataErr)
	}
	assistant, err := a.appendAssistantMessage(ctx, Message{
		ID: assistantID, ConversationID: conversationID, OwnerSubject: ownerSubject,
		Role: "assistant", Status: "complete", Content: answer.Content,
		Metadata: metadata, CreatedAt: time.Now().UTC(),
	})
	if err != nil {
		return QuestionTurn{}, fmt.Errorf("保存问股助手回答失败: %w", err)
	}
	return QuestionTurn{UserMessage: userMessage, AssistantMessage: assistant}, nil
}

type questionTurnMetadata struct {
	PreparationStatus  PreparationStatus   `json:"preparation_status"`
	Plan               *QuestionPlan       `json:"plan,omitempty"`
	SecurityResolution *SecurityResolution `json:"security_resolution,omitempty"`
	EvidenceSummary    json.RawMessage     `json:"evidence_summary,omitempty"`
	FailurePhase       string              `json:"failure_phase,omitempty"`
	FailureDetail      string              `json:"failure_detail,omitempty"`
	ProviderID         string              `json:"provider_id,omitempty"`
	ModelRequested     string              `json:"model_requested,omitempty"`
	ModelActual        string              `json:"model_actual,omitempty"`
	ModelVersion       string              `json:"model_version,omitempty"`
	RequestID          string              `json:"request_id,omitempty"`
	ResponseID         string              `json:"response_id,omitempty"`
	ModelStartedAt     time.Time           `json:"model_started_at,omitempty"`
	ModelFinishedAt    time.Time           `json:"model_finished_at,omitempty"`
	ModelDurationMS    int64               `json:"model_duration_ms,omitempty"`
}

var (
	questionFailureAuthorizationPattern = regexp.MustCompile(`(?i)(authorization["']?\s*[:=]\s*["']?)(?:[a-z]+\s+)?[^\s,;}"']+`)
	questionFailureSecretPattern        = regexp.MustCompile(`(?i)(api[_-]?key|access[_-]?token|refresh[_-]?token|secret|password)(["']?\s*[:=]\s*["']?)[^&\s,"'}]+`)
	questionFailureQueryPattern         = regexp.MustCompile(`(?i)([?&](?:token|key|secret|password|signature)=)[^&\s]+`)
)

// sanitizeQuestionFailureDetail 仅保存用于排查的简短错误原因，并遮盖常见凭据字段。
// 完整 Provider 响应和 Prompt 不会写入历史；诊断文本限制长度后才持久化。
func sanitizeQuestionFailureDetail(cause error) string {
	if cause == nil {
		return ""
	}
	detail := strings.TrimSpace(cause.Error())
	detail = questionFailureAuthorizationPattern.ReplaceAllString(detail, "$1[REDACTED]")
	detail = questionFailureSecretPattern.ReplaceAllString(detail, "$1$2[REDACTED]")
	detail = questionFailureQueryPattern.ReplaceAllString(detail, "$1[REDACTED]")
	runes := []rune(detail)
	if len(runes) > 256 {
		detail = string(runes[:256]) + "…"
	}
	return detail
}

// appendAssistantMessage 在请求取消后仍给助手消息留出短暂的持久化时间。
// 浏览器关闭或网络断开不应让已经开始的问股轮次只留下用户问题。
func (a *QuestionApplication) appendAssistantMessage(ctx context.Context, message Message) (Message, error) {
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return a.repository.AppendMessage(persistCtx, message)
}

// persistFailedTurn 记录失败阶段和脱敏后的短错误原因，不把完整 Provider 响应或 Prompt 写入历史。
func (a *QuestionApplication) persistFailedTurn(
	ctx context.Context,
	ownerSubject string,
	conversationID string,
	userMessage Message,
	assistantID string,
	content string,
	phase string,
	prepared PreparedQuestion,
	cause error,
) (QuestionTurn, error) {
	metadata, err := marshalQuestionTurnMetadata(questionTurnMetadata{
		PreparationStatus:  prepared.Status,
		Plan:               prepared.Plan,
		SecurityResolution: prepared.SecurityResolution,
		FailurePhase:       phase,
		FailureDetail:      sanitizeQuestionFailureDetail(cause),
	})
	if err != nil {
		return QuestionTurn{}, fmt.Errorf("生成问股失败消息元数据失败: %w", err)
	}
	assistant, err := a.appendAssistantMessage(ctx, Message{
		ID: assistantID, ConversationID: conversationID, OwnerSubject: ownerSubject,
		Role: "assistant", Status: "failed", Content: content,
		Metadata: metadata, CreatedAt: time.Now().UTC(),
	})
	if err != nil {
		return QuestionTurn{}, fmt.Errorf("保存问股失败消息失败: %w", err)
	}
	return QuestionTurn{UserMessage: userMessage, AssistantMessage: assistant}, nil
}

// buildQuestionWithRecentContext 将最近对话作为轻量上下文附在当前问题前面。
// 只取消息正文，不读取旧轮次的 Metadata 或 EvidenceSummary，避免把旧行情证据冒充本轮证据。
func buildQuestionWithRecentContext(question string, messages []Message, currentMessageID string) string {
	question = strings.TrimSpace(question)
	if maxQuestionLength-len([]rune(question))-80 <= 0 {
		return question
	}
	lines := make([]string, 0, len(messages))
	// 用户问题必须和唯一对应的成功助手回答组成完整轮次。
	// 如果多个用户问题连续出现，说明请求有并发交错，无法确认回答归属，这段上下文全部跳过。
	var pendingUser *Message
	ambiguousTurn := false
	for _, message := range messages {
		switch message.Role {
		case "user":
			if message.Status != "complete" || message.ID == currentMessageID {
				pendingUser = nil
				ambiguousTurn = false
				continue
			}
			if pendingUser != nil {
				ambiguousTurn = true
			}
			copy := message
			pendingUser = &copy
		case "assistant":
			if pendingUser != nil && !ambiguousTurn && message.Status == "complete" {
				for _, item := range []struct {
					role    string
					content string
				}{
					{role: "用户", content: pendingUser.Content},
					{role: "助手", content: message.Content},
				} {
					content := strings.TrimSpace(item.content)
					if content == "" {
						continue
					}
					runes := []rune(content)
					if len(runes) > 240 {
						content = string(runes[:240]) + "…"
					}
					lines = append(lines, item.role+"："+content)
				}
			}
			// 无论回答成功还是失败，都结束这段待配对的用户问题。
			pendingUser = nil
			ambiguousTurn = false
		default:
			pendingUser = nil
			ambiguousTurn = false
		}
	}
	if len(lines) == 0 {
		return question
	}
	// 从最新消息向前保留，历史太长时优先丢弃最早的内容。
	for len(lines) > 0 {
		history := strings.Join(lines, "\n")
		contextText := "此前对话（仅用于理解当前问题的指代，不代表本轮数据证据）：\n" + history +
			"\n当前问题：" + question
		if len([]rune(contextText)) <= maxQuestionLength {
			return contextText
		}
		lines = lines[1:]
	}
	return question
}

// marshalQuestionEvidenceSummary 只保存证据来源和质量摘要，不把整份日线载荷复制进消息元数据。
func marshalQuestionEvidenceSummary(data QuestionDataResult) (json.RawMessage, error) {
	if data.Prepared.Plan == nil || len(data.Prepared.Plan.Domains) != 1 {
		return nil, errors.New("问股证据摘要缺少唯一数据域")
	}
	switch data.Prepared.Plan.Domains[0] {
	case DomainGeneral:
		return json.Marshal(map[string]any{"domain": DomainGeneral, "project_evidence": false})
	case DomainQuote:
		if data.Quote == nil {
			return nil, errors.New("问股证据摘要缺少 Quote")
		}
		snapshot := data.Quote.Snapshot
		return json.Marshal(map[string]any{
			"domain": DomainQuote, "symbol": snapshot.Symbol,
			"source": snapshot.Source, "source_version": snapshot.SourceVersion,
			"quality_status": snapshot.QualityStatus, "quality_reasons": snapshot.QualityReasons,
		})
	case DomainDailyBars:
		if data.DailyBars == nil {
			return nil, errors.New("问股证据摘要缺少 DailyBars")
		}
		snapshot := data.DailyBars.Snapshot
		return json.Marshal(map[string]any{
			"domain": DomainDailyBars, "query": data.DailyBars.Query,
			"symbol": snapshot.Symbol, "interval": snapshot.Interval,
			"adjustment_basis": snapshot.AdjustmentBasis,
			"quality_status":   snapshot.QualityStatus, "warnings": snapshot.Warnings,
			"bar_count": len(snapshot.Bars),
		})
	default:
		return nil, errors.New("问股证据摘要包含不支持的数据域")
	}
}

func marshalQuestionTurnMetadata(value questionTurnMetadata) (json.RawMessage, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("序列化问股轮次元数据失败: %w", err)
	}
	return raw, nil
}

// newQuestionMessageID 使用随机 ID 区分同一会话中的并发问答轮次。
func newQuestionMessageID() (string, error) {
	var entropy [16]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return "", err
	}
	return "msg_" + hex.EncodeToString(entropy[:]), nil
}
