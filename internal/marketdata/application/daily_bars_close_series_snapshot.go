package application

import (
	"context"
	"errors"
	"fmt"

	"example.com/stock-analysis-flow/internal/marketdata/app"
	"example.com/stock-analysis-flow/internal/marketdata/snapshotport"
)

var ErrDailyBarsCloseSeriesSnapshotCreationUnavailable = errors.New("daily-bars close-series snapshot creator unavailable")

type DailyBarsCloseSeriesSnapshotReferences struct {
	SnapshotRef      string
	AuthorizationRef string
}

// DailyBarsCloseSeriesSnapshotCreator 是 Data 内部唯一的首批 SMA Close Series Snapshot 生产入口。
//
// 它负责串起一次 PIT 日线读取、Payload/Manifest 构建、持久化和授权签发。
// 创建接口只返回两个引用，不把行情内容直接交给 Quant；下游必须再通过授权读取入口取数。
type DailyBarsCloseSeriesSnapshotCreator struct {
	reader     app.DailyBarsV2Reader
	repository snapshotport.DailyBarsCloseSeriesSnapshotRepository
	owner      *DataAuthorizationOwner
}

func NewDailyBarsCloseSeriesSnapshotCreator(
	reader app.DailyBarsV2Reader,
	repository snapshotport.DailyBarsCloseSeriesSnapshotRepository,
	owner *DataAuthorizationOwner,
) (*DailyBarsCloseSeriesSnapshotCreator, error) {
	if reader == nil || repository == nil || owner == nil {
		return nil, ErrDailyBarsCloseSeriesSnapshotCreationUnavailable
	}
	return &DailyBarsCloseSeriesSnapshotCreator{reader: reader, repository: repository, owner: owner}, nil
}

// Create 读取一次 PIT V2 日线，构建并持久化不可变 Snapshot，最后签发绑定该 Snapshot 的授权。
// 授权签发失败时允许留下不可变 Snapshot，但绝不返回可消费引用。
func (c *DailyBarsCloseSeriesSnapshotCreator) Create(
	ctx context.Context,
	query app.DailyBarsQuery,
	purpose string,
) (DailyBarsCloseSeriesSnapshotReferences, error) {
	if c == nil || c.reader == nil || c.repository == nil || c.owner == nil || ctx == nil {
		return DailyBarsCloseSeriesSnapshotReferences{}, ErrDailyBarsCloseSeriesSnapshotCreationUnavailable
	}
	// 从可信调用上下文取得真正的服务身份，不能相信请求参数里自报的 caller。
	_, callerRef, _, err := trustedDataPrincipal(ctx)
	if err != nil {
		return DailyBarsCloseSeriesSnapshotReferences{}, err
	}
	// 只读取一次 V2 快照。交易日历、覆盖率和日线必须来自同一次评估，
	// 不能读取完日线后再查一份新日历拼进旧结果。
	read, err := c.reader.GetDailyBarsV2(ctx, query)
	if err != nil {
		return DailyBarsCloseSeriesSnapshotReferences{}, fmt.Errorf(
			"read PIT daily bars for Snapshot: %w", classifyDailyBarsReadError(err))
	}
	input, err := app.BuildDailyBarsCloseSeriesInput(query, read)
	if err != nil {
		return DailyBarsCloseSeriesSnapshotReferences{}, fmt.Errorf("build daily-bars close-series input: %w", err)
	}
	snapshot, err := app.BuildDailyBarsCloseSeriesSnapshot(input, callerRef, purpose)
	if err != nil {
		return DailyBarsCloseSeriesSnapshotReferences{}, fmt.Errorf("build daily-bars close-series Snapshot: %w", err)
	}
	if err := c.repository.SaveDailyBarsCloseSeriesSnapshot(ctx, snapshot); err != nil {
		return DailyBarsCloseSeriesSnapshotReferences{}, fmt.Errorf("persist daily-bars close-series Snapshot: %w", err)
	}
	// 先持久化不可变快照，再签发绑定该快照和用途的授权引用。
	// 如果签发失败，快照可能作为不可消费记录留在库里，但不会把引用返回给调用方。
	authorizationRef, err := c.owner.Issue(ctx, snapshot.Manifest.SnapshotRef, purpose)
	if err != nil {
		return DailyBarsCloseSeriesSnapshotReferences{}, fmt.Errorf("Snapshot persisted but authorization was not issued: %w", err)
	}
	return DailyBarsCloseSeriesSnapshotReferences{
		SnapshotRef: snapshot.Manifest.SnapshotRef, AuthorizationRef: authorizationRef,
	}, nil
}

// classifyDailyBarsReadError 只把"PIT 查不到可用日线"这一个已确认的输入缺口
// 分类为 CloseSeriesInputError；存储故障、参数错误等保持原错误不动。
//
// Detail 保留原始错误文本，服务端日志仍能看到具体是缺数据、还是数据不自洽，
// 而 Quant 侧只按 Reason 投影稳定 reason code，不解析文本。
func classifyDailyBarsReadError(err error) error {
	if err == nil || !errors.Is(err, app.ErrDailyBarsPITNotFound) {
		return err
	}
	return &app.CloseSeriesInputError{
		Reason: app.CloseSeriesInputPITUnavailable,
		Detail: err.Error(),
	}
}
