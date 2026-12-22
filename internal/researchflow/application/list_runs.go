package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// RunHistoryCursor 是稳定的历史分页位置。
// CreatedAt 与 RunRef 共同构成排序键，避免同一时间创建的 Run 在翻页时丢失。
type RunHistoryCursor struct {
	CreatedAt time.Time
	RunRef    string
}

// RunHistoryItem 只包含历史列表需要的摘要，不包含参数快照或 Stage Output。
type RunHistoryItem struct {
	RunRef             string
	Status             string
	TemplateRef        string
	TemplateVersion    string
	SystemAsOf         time.Time
	CreatedAt          time.Time
	StartedAt          *time.Time
	FinishedAt         *time.Time
	// ResultAvailable 表示 Run 已持久化结果摘要或完整报告引用。
	ResultAvailable    bool
	TerminationReason  *string
}

// RunHistoryReader 是 Researchflow 自己的只读存储 Port。
// callerRef 必须来自可信身份上下文，不能直接采用浏览器传入的值。
type RunHistoryReader interface {
	ListRuns(context.Context, string, *RunHistoryCursor, int) ([]RunHistoryItem, error)
}

// RunHistoryPage 是一次分页查询的结果。NextCursor 为空表示已经到达最后一页。
type RunHistoryPage struct {
	Items      []RunHistoryItem
	NextCursor *RunHistoryCursor
}

// ListRunsService 负责从可信身份取得 CallerRef，并校验分页参数。
type ListRunsService struct {
	identity RequestIdentity
	reader   RunHistoryReader
}

func NewListRunsService(identity RequestIdentity, reader RunHistoryReader) (*ListRunsService, error) {
	if identity == nil || reader == nil {
		return nil, errors.New("Researchflow ListRuns dependencies are incomplete")
	}
	return &ListRunsService{identity: identity, reader: reader}, nil
}

// ListRuns 只查询当前登录 Owner 创建的 Run。
// 多取一条用于判断是否还有下一页，返回给 HTTP 的记录数仍不超过 limit。
func (s *ListRunsService) ListRuns(ctx context.Context, limit int, before *RunHistoryCursor) (RunHistoryPage, error) {
	if s == nil || s.identity == nil || s.reader == nil {
		return RunHistoryPage{}, errors.New("Researchflow ListRuns service is not configured")
	}
	if limit < 1 || limit > 50 {
		return RunHistoryPage{}, fmt.Errorf("%w: Researchflow history page size must be between 1 and 50", ErrInvalidCommand)
	}
	if before != nil && (before.CreatedAt.IsZero() || strings.TrimSpace(before.RunRef) == "" ||
		before.RunRef != strings.TrimSpace(before.RunRef) || len(before.RunRef) > 255) {
		return RunHistoryPage{}, fmt.Errorf("%w: Researchflow history cursor is invalid", ErrInvalidCommand)
	}

	// Owner 身份只从已验证的 Session Principal 读取，不能由 Query 参数指定。
	callerRef, err := s.identity.AuthenticatedCallerRef(ctx)
	if err != nil || strings.TrimSpace(callerRef) == "" || callerRef != strings.TrimSpace(callerRef) {
		return RunHistoryPage{}, fmt.Errorf("%w: %v", ErrUnauthenticated, err)
	}
	items, err := s.reader.ListRuns(ctx, callerRef, before, limit+1)
	if err != nil {
		return RunHistoryPage{}, fmt.Errorf("list Researchflow Run history: %w", err)
	}
	if len(items) > limit+1 {
		return RunHistoryPage{}, errors.New("Researchflow Run history reader exceeded the requested page size")
	}
	if err := validateRunHistoryItems(items); err != nil {
		return RunHistoryPage{}, err
	}
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		cursor := RunHistoryCursor{CreatedAt: last.CreatedAt.UTC(), RunRef: last.RunRef}
		page := RunHistoryPage{Items: cloneRunHistoryItems(items), NextCursor: &cursor}
		return page, nil
	}
	return RunHistoryPage{Items: cloneRunHistoryItems(items)}, nil
}

func cloneRunHistoryItems(items []RunHistoryItem) []RunHistoryItem {
	out := make([]RunHistoryItem, len(items))
	copy(out, items)
	for i := range out {
		if items[i].StartedAt != nil {
			value := items[i].StartedAt.UTC()
			out[i].StartedAt = &value
		}
		if items[i].FinishedAt != nil {
			value := items[i].FinishedAt.UTC()
			out[i].FinishedAt = &value
		}
		if items[i].TerminationReason != nil {
			value := *items[i].TerminationReason
			out[i].TerminationReason = &value
		}
		out[i].SystemAsOf = items[i].SystemAsOf.UTC()
		out[i].CreatedAt = items[i].CreatedAt.UTC()
	}
	return out
}

// validateRunHistoryItems 防止 Storage Adapter 的错误数据被当成正常历史记录返回。
func validateRunHistoryItems(items []RunHistoryItem) error {
	for index, item := range items {
		if strings.TrimSpace(item.RunRef) == "" || item.RunRef != strings.TrimSpace(item.RunRef) ||
			len(item.RunRef) > 255 || !validRunStatus(item.Status) ||
			strings.TrimSpace(item.TemplateRef) == "" || strings.TrimSpace(item.TemplateVersion) == "" ||
			item.SystemAsOf.IsZero() || item.CreatedAt.IsZero() {
			return errors.New("Researchflow Run history reader returned an invalid summary")
		}
		if index == 0 {
			continue
		}
		previous := items[index-1]
		// 查询结果必须严格按创建时间和 RunRef 倒序，否则游标分页会漏记录或重复记录。
		if previous.CreatedAt.Before(item.CreatedAt) ||
			(previous.CreatedAt.Equal(item.CreatedAt) && previous.RunRef <= item.RunRef) {
			return errors.New("Researchflow Run history reader returned an unstable ordering")
		}
	}
	return nil
}
