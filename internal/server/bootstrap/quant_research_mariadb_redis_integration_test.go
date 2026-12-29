package bootstrap

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	mysql "github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"

	marketdatabootstrap "example.com/stock-analysis-flow/internal/marketdata/bootstrap"
	marketdataconfig "example.com/stock-analysis-flow/internal/marketdata/config"
	marketdatamodel "example.com/stock-analysis-flow/internal/marketdata/model"
	marketdatarepository "example.com/stock-analysis-flow/internal/marketdata/repository"
	newsstorage "example.com/stock-analysis-flow/internal/news/adapters/storage"
	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newsdomain "example.com/stock-analysis-flow/internal/news/domain"
	newsstage "example.com/stock-analysis-flow/internal/news/stage"
	platformhttpclient "example.com/stock-analysis-flow/internal/platform/httpclient"
	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
	platformstorage "example.com/stock-analysis-flow/internal/platform/storage"
	quantbootstrap "example.com/stock-analysis-flow/internal/quant/bootstrap"
	quantresult "example.com/stock-analysis-flow/internal/quant/result"
	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	researchflowapplication "example.com/stock-analysis-flow/internal/researchflow/application"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	researchflowdomain "example.com/stock-analysis-flow/internal/researchflow/domain"
	researchflowstorage "example.com/stock-analysis-flow/internal/researchflow/storage"
	serverconfig "example.com/stock-analysis-flow/internal/server/config"
	serverresources "example.com/stock-analysis-flow/internal/server/resources"
)

const quantResearchL3TestEnv = "QUANT_RESEARCH_MARIADB_REDIS_L3_TEST"

// seedQuantFactorResearchL3Calendar 为横截面快照提供覆盖 Run 截止日期的独立日历。
// 只把 L3 已写入真实历史 K 线的日期标记为交易日，避免合成不存在的行情覆盖。
func seedQuantFactorResearchL3Calendar(
	t *testing.T, ctx context.Context, db *sql.DB, store *marketdatarepository.Store,
) {
	t.Helper()
	var databaseNow time.Time
	if err := db.QueryRowContext(ctx, "SELECT UTC_TIMESTAMP(6)").Scan(&databaseNow); err != nil {
		t.Fatalf("read MariaDB clock for factor-research calendar: %v", err)
	}
	databaseNow = databaseNow.UTC()
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("load Shanghai timezone for factor-research calendar: %v", err)
	}
	calendarEndDate := databaseNow.In(shanghai).Format("2006-01-02")
	if databaseNow.In(shanghai).Hour() < 15 {
		calendarEndDate = databaseNow.In(shanghai).AddDate(0, 0, -1).Format("2006-01-02")
	}
	const calendarStartDate = "2026-09-25"
	start, err := time.Parse("2006-01-02", calendarStartDate)
	if err != nil {
		t.Fatal(err)
	}
	end, err := time.Parse("2006-01-02", calendarEndDate)
	if err != nil {
		t.Fatal(err)
	}
	tradingDates := make(map[string]struct{})
	for _, date := range l3SeedTradingDates(t, l3SeedBarsCount) {
		if date >= calendarStartDate && date <= calendarEndDate {
			tradingDates[date] = struct{}{}
		}
	}
	items := make([]marketdatamodel.TradingCalendarDay, 0, int(end.Sub(start)/(24*time.Hour))+1)
	tradingDays := 0
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		date := day.Format("2006-01-02")
		_, isTradingDay := tradingDates[date]
		items = append(items, marketdatamodel.TradingCalendarDay{Date: date, IsTradingDay: isTradingDay})
		if isTradingDay {
			tradingDays++
		}
	}
	snapshot := &marketdatamodel.TradingCalendarSnapshot{
		Market: "cn_a_share", StartDate: calendarStartDate, EndDate: calendarEndDate,
		TotalDays: len(items), TradingDays: tradingDays, Items: items,
		Source: "l3-factor-research-calendar", SourceVersion: "l3-factor-research-calendar-v1",
		FetchedAt: databaseNow.Add(-3 * time.Hour), QualityStatus: marketdatamodel.QualityValid,
	}
	if ref, _, saveErr := store.SaveTradingCalendarSnapshot(ctx, snapshot, databaseNow.Add(-time.Minute)); saveErr != nil || ref == "" {
		t.Fatalf("save cross-sectional L3 trading calendar ref=%q err=%v", ref, saveErr)
	}
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// TestQuantResearchMariaDBRedisL3 verifies the production composition path for
// quant.research against real MariaDB and Redis: the template is published, an
// Owner creates a Run carrying the per-Stage parameter envelope, and the Run is
// persisted with four pending Stages. It is opt-in because it needs real
// services; CI wires the services through integration-ci.yml.
func TestQuantResearchMariaDBRedisL3(t *testing.T) {
	if os.Getenv(quantResearchL3TestEnv) != "1" {
		t.Skip("set QUANT_RESEARCH_MARIADB_REDIS_L3_TEST=1 with MariaDB and Redis configured")
	}
	adminDSN := os.Getenv("SERVER_RELAY_TEST_MYSQL_DSN")
	redisAddr := os.Getenv("PLATFORM_REDIS_ADDR")
	if adminDSN == "" || redisAddr == "" {
		t.Fatal("L3 requires SERVER_RELAY_TEST_MYSQL_DSN and PLATFORM_REDIS_ADDR")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	adminConfig, err := mysql.ParseDSN(adminDSN)
	if err != nil {
		t.Fatalf("parse MariaDB admin DSN: %v", err)
	}
	if adminConfig.Net != "tcp" {
		t.Fatalf("MariaDB admin DSN network=%q, want tcp", adminConfig.Net)
	}
	host, port, err := net.SplitHostPort(adminConfig.Addr)
	if err != nil {
		t.Fatalf("parse MariaDB address: %v", err)
	}
	admin, err := sql.Open("mysql", adminDSN)
	if err != nil {
		t.Fatalf("open MariaDB admin: %v", err)
	}
	if err := admin.PingContext(ctx); err != nil {
		_ = admin.Close()
		t.Fatalf("ping MariaDB admin: %v", err)
	}

	database := fmt.Sprintf("quant_research_l3_%d", time.Now().UTC().UnixNano())
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE `"+database+"` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"); err != nil {
		_ = admin.Close()
		t.Fatalf("create isolated database: %v", err)
	}
	databaseConfig := *adminConfig
	databaseConfig.DBName = database
	connector, err := mysql.NewConnector(&databaseConfig)
	if err != nil {
		_, _ = admin.ExecContext(context.Background(), "DROP DATABASE IF EXISTS `"+database+"`")
		_ = admin.Close()
		t.Fatalf("create isolated connector: %v", err)
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(16)
	t.Cleanup(func() {
		_ = db.Close()
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		_, _ = admin.ExecContext(cleanupCtx, "DROP DATABASE IF EXISTS `"+database+"`")
		_ = admin.Close()
	})
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping isolated MariaDB: %v", err)
	}

	migrationRegistry, err := newMigrationRegistry()
	if err != nil {
		t.Fatalf("create migration registry: %v", err)
	}
	report, err := migrationRegistry.RunWithReport(ctx, db)
	if err != nil {
		t.Fatalf("apply migrations: report=%+v error=%v", report, err)
	}

	// Seed real PIT rows through production repository APIs so the real Worker's
	// Data Module can construct authorized Close Series / facts Snapshots from
	// MariaDB. Every gate (PIT timestamps, normalization version, exact-value
	// evidence, valid calendar, published policies) is satisfied by the fixtures
	// in quant_research_l3_seed_test.go; no snapshot is forged. See doc/quant/14.
	l3DataStore, err := marketdatarepository.NewWithBorrowedDB(db)
	if err != nil {
		t.Fatalf("create L3 seed Data store: %v", err)
	}
	seedQuantResearchL3(t, ctx, db, l3DataStore)

	redisClient, err := platformstorage.OpenRedis(ctx, redis.Options{
		Addr: redisAddr, Password: os.Getenv("REDIS_PASSWORD"), DB: 15,
	}, 5*time.Second)
	if err != nil {
		t.Fatalf("open Redis: %v", err)
	}
	t.Cleanup(func() { _ = redisClient.Close() })

	httpClient, err := platformhttpclient.New(platformhttpclient.Config{})
	if err != nil {
		t.Fatalf("create Platform HTTP client: %v", err)
	}
	defer httpClient.CloseIdleConnections()

	shared := &serverresources.Resources{DB: db, Redis: redisClient, HTTPClient: httpClient}
	dataCfg := marketdataconfig.Config{
		ProviderPriority: []string{"eastmoney"},
		ProviderSettings: map[string]marketdataconfig.ProviderSettings{
			// R2: Risk Stage now creates an authorized intraday order-book Snapshot;
			// Eastmoney push2 requires the quote origin, which also covers order book.
			"eastmoney": {Enabled: true, Quote: true, DailyBars: true, OrderBook: true},
		},
	}
	dataModule, err := marketdatabootstrap.NewWithResources(
		dataCfg, db, redisClient, marketdatabootstrap.Dependencies{},
	)
	if err != nil {
		t.Fatalf("create Data Module: %v", err)
	}
	t.Cleanup(func() { _ = dataModule.Close(context.Background()) })

	newsRepository, err := newsmodulebootstrap.NewRepository(db)
	if err != nil {
		t.Fatalf("create News Repository: %v", err)
	}
	capacity := serverconfig.ResearchflowCapacity{Configured: true, MaxQueuedRuns: 10, MaxWorkers: 1}
	owner, err := newResearchflowOwnerComposition(ctx, shared, newsRepository, newsconfig.Config{}, capacity, 90*time.Second, dataModule)
	if err != nil {
		t.Fatalf("create Researchflow Owner composition with Data Module: %v", err)
	}
	if err := owner.publishWorkflowTemplate(ctx); err != nil {
		t.Fatalf("publish workflow templates: %v", err)
	}

	// Assert the opaque Researchflow WorkflowSet exposes the published template identity.
	// Its Stage composition is verified through the real CreateRun result below.
	templateFound := false
	for _, summary := range owner.execution.workflowSet.TemplateSummaries() {
		if summary.Ref == "quant.research" &&
			summary.Version == "1.4.1" {
			templateFound = true
			break
		}
	}
	if !templateFound {
		t.Fatal("production WorkflowSet does not contain current quant.research@1.4.1")
	}

	// 历史 Run 的截止点取交易日上海时区日末，不依赖已移除的时间工具包。
	shanghaiLocation, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("load Shanghai timezone for historical L3 Run: %v", err)
	}
	tradeDate, err := time.ParseInLocation("2006-01-02", l3SeedRiskTradeDate, shanghaiLocation)
	if err != nil {
		t.Fatalf("parse historical L3 trade date: %v", err)
	}
	expectedSystemAsOf := tradeDate.AddDate(0, 0, 1).Add(-time.Nanosecond).UTC()
	precollectedOrderBookRef, precollectedOrderBookAsOf := seedQuantResearchL3OrderBook(
		t, ctx, l3DataStore, l3SeedRiskTradeDate, expectedSystemAsOf,
	)
	precollectedLimitPoolRef, precollectedLimitPoolAsOf := seedQuantResearchL3LimitPool(
		t, ctx, l3DataStore, l3SeedSymbol, l3SeedRiskTradeDate, expectedSystemAsOf,
	)

	parameters, err := os.ReadFile("../../../doc/researchflow/golden/quant-research-parameters-2.0.0.golden.json")
	if err != nil {
		t.Fatalf("read quant.research 2.0.0 golden: %v", err)
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(parameters, &envelope); err != nil {
		t.Fatalf("decode quant.research golden: %v", err)
	}
	if _, ok := envelope["stages"]; !ok {
		t.Fatal("quant.research golden has no stages envelope")
	}

	principalCtx, err := platformsecurity.WithPrincipal(ctx, platformsecurity.Principal{
		Kind: platformsecurity.IdentityOwner, AuthMethod: platformsecurity.AuthMethodOwnerSession, Subject: "owner",
	})
	if err != nil {
		t.Fatalf("create Owner principal: %v", err)
	}
	created, err := owner.createRun.CreateRun(principalCtx, researchflowapplication.CreateRunCommand{
		SchemaVersion:  "1.0.0",
		IdempotencyKey: fmt.Sprintf("quant-research-l3-%d", time.Now().UTC().UnixNano()),
		TemplateRef:    "quant.research", TemplateVersion: "1.4.1",
		InputSnapshotRefs: []string{}, Parameters: parameters,
	})
	if err != nil {
		t.Fatalf("create quant.research Run: %v", err)
	}
	if len(created.Stages) != 5 {
		t.Fatalf("created quant.research Stage count = %d, want 5", len(created.Stages))
	}
	for _, code := range []string{"quant.sma20", "quant.factor", "quant.trend", "quant.risk", "quant.strategy.evaluate"} {
		found := false
		for _, stage := range created.Stages {
			if stage.StageCode == code {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("created quant.research Run is missing Stage %s", code)
		}
	}
	// Run 截止时间由创建 Run 时的数据库时钟冻结，不从 Risk.trade_date 推导。
	// 历史 trade_date 只约束行情/策略业务日期，不能反向改写 Run 的系统创建时间。
	if !created.Run.SystemAsOf.After(expectedSystemAsOf) {
		t.Fatalf("Run system_as_of = %s, want database creation time after historical trade date cutoff %s", created.Run.SystemAsOf, expectedSystemAsOf)
	}
	if !precollectedOrderBookAsOf.Before(created.Run.SystemAsOf) ||
		!precollectedLimitPoolAsOf.Before(created.Run.SystemAsOf) {
		t.Fatalf("pre-observed risk snapshots must precede Run cutoff: order_book=%s limit_pool=%s cutoff=%s",
			precollectedOrderBookAsOf, precollectedLimitPoolAsOf, created.Run.SystemAsOf)
	}
	loaded, err := owner.getRun.GetRun(principalCtx, created.Run.RunRef)
	if err != nil {
		t.Fatalf("read persisted quant.research Run: %v", err)
	}

	if loaded.Run.Status != string(researchflowdomain.RunCreated) || len(loaded.Stages) != 5 {
		t.Fatalf("persisted Run shape: status=%s stages=%d", loaded.Run.Status, len(loaded.Stages))
	}
	for _, stage := range loaded.Stages {
		// 未选择策略时，可选策略 Stage 应在创建阶段跳过，不进入 Worker。
		if stage.StageCode == "quant.strategy.evaluate" {
			if stage.Status != string(researchflowdomain.StageSkipped) {
				t.Fatalf("optional strategy Stage status = %s, want skipped", stage.Status)
			}
			continue
		}
		if stage.Status != string(researchflowdomain.StagePending) {
			t.Fatalf("Stage %s status = %s, want pending", stage.StageCode, stage.Status)
		}
	}

	// Start a real Server Worker OS process against the same isolated MariaDB
	// and Redis. The Run must be claimed, executed and finalized by production
	// code; the parent only polls the persisted state.
	values := map[string]string{
		workerBootstrapHelperEnv:                "1",
		"SERVER_ROLE":                           "worker",
		"DB_HOST":                               host,
		"DB_PORT":                               port,
		"DB_USER":                               adminConfig.User,
		"DB_PASSWORD":                           adminConfig.Passwd,
		"DB_NAME":                               database,
		"DB_PARAMS":                             "charset=utf8mb4&parseTime=true&loc=UTC",
		"REDIS_ADDR":                            redisAddr,
		"REDIS_PASSWORD":                        os.Getenv("REDIS_PASSWORD"),
		"REDIS_DB":                              os.Getenv("REDIS_DB"),
		"RESEARCHFLOW_MAX_QUEUED_RUNS":          "10",
		"RESEARCHFLOW_MAX_WORKERS":              "1",
		"RESEARCHFLOW_RUN_DEADLINE":             "5m",
		"RESEARCHFLOW_LOCAL_WORKERS":            "1",
		"PLATFORM_SERVICE_CREDENTIALS":          `[{"name":"quant","token_env":"QUANT_SERVICE_TOKEN","scopes":["data:read"]}]`,
		"QUANT_SERVICE_TOKEN":                   "quant-worker-integration-token-0123456789abcdef",
		"NOTIFICATION_EVENT_MAX_ENVELOPE_BYTES": "65536",
		"NOTIFICATION_EVENT_MAX_PAYLOAD_BYTES":  "32768",
		"NOTIFICATION_EVENT_MAX_JSON_DEPTH":     "32",
		"HTTP_ADDR":                             "127.0.0.1:0",
		"HTTP_READ_TIMEOUT":                     "not-a-duration",
	}
	child := startWorkerBootstrapChild(t, values)
	defer child.killIfRunning()
	child.waitReady(t)

	deadline := time.Now().Add(45 * time.Second)
	for {
		select {
		case childErr := <-child.waitDone:
			child.finished = true
			t.Fatalf("Worker OS process exited during L3 acceptance: %v\n%s", childErr, child.output.String())
		default:
		}
		loaded, err = owner.getRun.GetRun(principalCtx, created.Run.RunRef)
		if err != nil {
			t.Fatalf("poll persisted Run: %v", err)
		}
		if researchflowdomain.RunStatus(loaded.Run.Status).Terminal() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("Run %s did not reach a terminal state; status=%s\n%s", created.Run.RunRef, loaded.Run.Status, child.output.String())
		}
		time.Sleep(50 * time.Millisecond)
	}

	if len(loaded.Stages) != 5 {
		t.Fatalf("terminal Run has %d Stages, want 5", len(loaded.Stages))
	}
	for _, stage := range loaded.Stages {
		if !researchflowdomain.StageStatus(stage.Status).Terminal() {
			t.Fatalf("Stage %s did not reach a terminal state: %s", stage.StageCode, stage.Status)
		}
		// 被 Applicability 跳过的策略 Stage 不会创建 Attempt；其余四个 Stage 必须真实执行。
		if stage.StageCode == "quant.strategy.evaluate" {
			if stage.Status != string(researchflowdomain.StageSkipped) || stage.AttemptNo != 0 {
				t.Fatalf("unselected strategy Stage should stay skipped without Attempt: status=%s attempt=%d", stage.Status, stage.AttemptNo)
			}
			continue
		}
		if stage.AttemptNo < 1 {
			t.Fatalf("Stage %s was never dispatched by the real Worker", stage.StageCode)
		}
	}
	for _, stage := range loaded.Stages {
		t.Logf("L3 terminal stage: code=%s status=%s attempt=%d reasons=%v output_ref=%v",
			stage.StageCode, stage.Status, stage.AttemptNo, stage.ReasonCodes, stage.OutputRef)
	}
	if loaded.Run.Status != string(researchflowdomain.RunSucceeded) {
		t.Fatalf("L3 Run status=%s, want succeeded\n%s", loaded.Run.Status, child.output.String())
	}
	wantStageStatus := map[string]string{
		"quant.sma20":             string(researchflowdomain.StageDegraded),
		"quant.factor":            string(researchflowdomain.StageSucceeded),
		"quant.trend":             string(researchflowdomain.StageSucceeded),
		"quant.risk":              string(researchflowdomain.StageSucceeded),
		"quant.strategy.evaluate": string(researchflowdomain.StageSkipped),
	}
	stagesByCode := make(map[string]researchflowapplication.StageSnapshot, len(loaded.Stages))
	for _, stage := range loaded.Stages {
		stagesByCode[stage.StageCode] = stage
		want, ok := wantStageStatus[stage.StageCode]
		if !ok {
			t.Fatalf("unexpected Stage %s in quant.research Run", stage.StageCode)
		}
		if stage.Status != want {
			t.Fatalf("Stage %s status=%s reasons=%v, want %s\n%s", stage.StageCode, stage.Status, stage.ReasonCodes, want, child.output.String())
		}
		// 未选择策略时，该可选 Stage 应跳过且不生成 Stage Output。
		if stage.StageCode == "quant.strategy.evaluate" {
			if stage.OutputRef != nil {
				t.Fatalf("skipped strategy Stage unexpectedly has OutputRef: %s", *stage.OutputRef)
			}
			continue
		}
		if stage.OutputRef == nil {
			t.Fatalf("Stage %s has no persisted output; reasons=%v", stage.StageCode, stage.ReasonCodes)
		}
	}
	for code, want := range wantStageStatus {
		if _, ok := stagesByCode[code]; !ok {
			t.Fatalf("quant.research Run is missing Stage %s (want %s)", code, want)
		}
	}
	sma := stagesByCode["quant.sma20"]
	if len(sma.ReasonCodes) != 1 || sma.ReasonCodes[0] != "quant_sma20_insufficient_data" {
		t.Fatalf("sma20 reasons=%v, want [quant_sma20_insufficient_data]", sma.ReasonCodes)
	}

	riskStage := stagesByCode["quant.risk"]
	stageOutputResources := newResearchflowStageOutputResourceReaderForTest(t, db)
	riskPayloadResource, err := stageOutputResources.GetStageOutputResource(ctx, *riskStage.OutputRef)
	if err != nil {
		t.Fatalf("read risk Stage payload: %v", err)
	}
	var riskPayload quantstage.RiskOutput
	if err := json.Unmarshal(riskPayloadResource.Content, &riskPayload); err != nil {
		t.Fatalf("decode risk Stage payload: %v", err)
	}
	if riskPayload.Status != "pass" || riskPayload.ResultStatus != "completed" {
		t.Fatalf("risk decision=%s result_status=%s, want pass/completed after price_limit is verified", riskPayload.Status, riskPayload.ResultStatus)
	}
	if len(riskPayload.MissingFacts) != 0 {
		t.Fatalf("risk missing_facts=%v, want none once all three fact classes are verified", riskPayload.MissingFacts)
	}
	// 三类事实各有独立快照与授权：固定六段，且三个快照引用互不相同。
	if len(riskPayload.InputRefs) != 6 {
		t.Fatalf("risk input_refs=%v, want six evidence references (three snapshot/authorization pairs)", riskPayload.InputRefs)
	}
	if riskPayload.InputRefs[0] == riskPayload.InputRefs[2] ||
		riskPayload.InputRefs[0] == riskPayload.InputRefs[4] ||
		riskPayload.InputRefs[2] == riskPayload.InputRefs[4] {
		t.Fatalf("risk input_refs=%v, want three distinct snapshot references", riskPayload.InputRefs)
	}
	if riskPayload.InputRefs[2] != precollectedOrderBookRef {
		t.Fatalf("risk order-book snapshot ref=%s, want precollected ref %s",
			riskPayload.InputRefs[2], precollectedOrderBookRef)
	}
	if riskPayload.InputRefs[4] != precollectedLimitPoolRef {
		t.Fatalf("risk limit-pool snapshot ref=%s, want precollected ref %s",
			riskPayload.InputRefs[4], precollectedLimitPoolRef)
	}

	// ---- 阶段 2.2 C 组：Run 关联结果读取端到端贯通 ----
	// Researchflow 已通过 Owner GetRun 验证 Run 资源归属；Quant 只校验 Run/Stage
	// Output 与 result_id 的关联，再读取并验证不可变结果，不再依赖策略发布或版本。
	if owner.execution.quantResultReader == nil {
		t.Fatal("生产组合根未装配 quantResultReader")
	}
	readResult := func(runRef, resultID string) (quantresult.Envelope, error) {
		return owner.execution.readQuantResultForRun(ctx, runRef, resultID)
	}
	assertDenied := func(label, runRef, resultID string) {
		t.Helper()
		envelope, readErr := readResult(runRef, resultID)
		if readErr == nil || envelope.ResultID != "" || envelope.AuthorizationRef != "" {
			t.Fatalf("%s: 期望拒绝无关联结果，实际 envelope=%+v err=%v", label, envelope, readErr)
		}
	}

	// 从四份真实 Stage Output 提取 result_id，并确认 Stage 已登记关联规格。
	resultIDs := make(map[string]string, len(stagesByCode))
	for code, stage := range stagesByCode {
		// 策略 Stage 未选择时没有 Quant Result；四个基础 Stage 才提取 result_id。
		if code == "quant.strategy.evaluate" {
			if stage.Status != string(researchflowdomain.StageSkipped) || stage.OutputRef != nil {
				t.Fatalf("unselected strategy Stage should be skipped without OutputRef: status=%s output_ref=%v", stage.Status, stage.OutputRef)
			}
			continue
		}
		resource, resourceErr := stageOutputResources.GetStageOutputResource(ctx, *stage.OutputRef)
		if resourceErr != nil {
			t.Fatalf("read %s Stage Output: %v", code, resourceErr)
		}
		_, supported := quantStageAssociationSpecFor(code)
		if !supported {
			t.Fatalf("Stage %s 未登记 Quant 结果关联规格表", code)
		}
		id, extractErr := quantResultIDFromPayload(json.RawMessage(resource.Content))
		if extractErr != nil || id == "" {
			t.Fatalf("extract %s result_id: %q %v", code, id, extractErr)
		}
		resultIDs[code] = id
	}
	if len(resultIDs) != 4 {
		t.Fatalf("expected 4 Quant result_ids, got %d", len(resultIDs))
	}

	// 同 Run 的四类结果都应可读；诊断仅记录结果读取事实，不再记录策略版本。
	for code, id := range resultIDs {
		envelope, readErr := readResult(created.Run.RunRef, id)
		if readErr != nil {
			t.Fatalf("同 Run 读取 %s(%s) 失败: %v", code, id, readErr)
		}
		if envelope.ResultID != id || envelope.AuthorizationRef == "" || envelope.Payload == nil {
			t.Fatalf("同 Run %s Envelope 不完整: %+v", code, envelope)
		}
		var decision, reason string
		if err := db.QueryRowContext(ctx,
			`SELECT decision, reason_code FROM quant_access_audit WHERE run_ref = ? AND resource_ref = ? ORDER BY audit_id DESC LIMIT 1`,
			created.Run.RunRef, id).Scan(&decision, &reason); err != nil {
			t.Fatalf("read result audit for %s: %v", code, err)
		}
		if decision != "allowed" || reason != "result_read" {
			t.Fatalf("%s audit = %s/%s, want allowed/result_read", code, decision, reason)
		}
	}

	// ---- 阶段 2.3：Server 结果读取链在真实组合根 + 真库上贯通 ----
	// 复用已装配的 Stage Output Reader 与 GetResult，经 Run 的已授权 Stage
	// 集合发现 result_id，再读取受限投影；HTTP 层只做 DTO 投影，不访问 Repository。
	if owner.execution.stageOutputReader == nil || owner.execution.quantResultsForRun == nil {
		t.Fatal("生产组合根未装配 Quant Run 结果发现用例")
	}
	readService := researchflowRunResultReadService{runs: owner.getRun, reader: owner.execution}
	readEnvelopes, readEnvelopesErr := readService.ReadRunResults(principalCtx, created.Run.RunRef)
	if readEnvelopesErr != nil {
		t.Fatalf("2.3 真库结果读取失败: %v", readEnvelopesErr)
	}
	if len(readEnvelopes) != 4 {
		t.Fatalf("2.3 结果读取 = %d, want 4", len(readEnvelopes))
	}
	projectedTypes := map[string]bool{}
	for _, envelope := range readEnvelopes {
		projected, projectErr := projectQuantResultForRead(envelope)
		if projectErr != nil {
			t.Fatalf("2.3 投影 %s 失败: %v", envelope.ResultType, projectErr)
		}
		projectedTypes[envelope.ResultType] = true
		if envelope.ResultType == "risk" && len(projected.Payload) != 0 {
			t.Fatal("2.3 risk 投影不得暴露 RiskDecision 原始结构")
		}
		if envelope.ResultType != "risk" && len(projected.Payload) == 0 {
			t.Fatalf("2.3 %s 投影应携带强类型 payload", envelope.ResultType)
		}
	}
	for _, wantType := range []string{"indicator", "factor", "trend", "risk"} {
		if !projectedTypes[wantType] {
			t.Fatalf("2.3 缺少 %s 结果投影，实际 %v", wantType, projectedTypes)
		}
	}
	// Result 发现入口只接收 RunRef，并从持久化读取 Stage；不存在的 Run 不能借用其他 Run 的 Stage 集合。
	if _, crossErr := owner.execution.quantResultsForRun.Execute(
		ctx, "run:researchflow:forged-l3",
	); crossErr == nil {
		t.Fatal("2.3 不存在的 Run 不得读取其他 Run 的结果")
	}

	// 再创建一个真正选择策略的 Run，验证策略 Stage 在 MariaDB/Redis Worker 中执行并持久化 Output。
	// 三条规则分别需要 6、20、21 根收盘价，验证策略输入准备器会从固定版本派生多个 Factor。
	if owner.strategyDefinitions == nil {
		t.Fatal("生产组合根未装配策略定义服务")
	}
	strategyDefinition := testQuantStrategyDefinition()
	strategyDefinition.Name = "L3 多因子动量策略"
	strategyDefinition.Rules = json.RawMessage(`{"entry":{"combination":"all","rules":[{"rule_id":"momentum-positive","metric_code":"momentum_5d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gte","threshold":"-1"},{"rule_id":"ma-distance-valid","metric_code":"ma20_distance","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gte","threshold":"-1"}]},"exit":{"combination":"all","rules":[{"rule_id":"momentum-20-positive","metric_code":"momentum_20d","schema_version":"1.0.0","algorithm_version":"1.0.0","operator":"gte","threshold":"-1"}]}}`)
	strategyVersion, err := owner.strategyDefinitions.Create(principalCtx, strategyDefinition)
	if err != nil {
		t.Fatalf("在 MariaDB 创建策略定义: %v", err)
	}
	var strategyParameters struct {
		Stages map[string]json.RawMessage `json:"stages"`
	}
	if err := json.Unmarshal(parameters, &strategyParameters); err != nil {
		t.Fatalf("decode strategy Run parameters: %v", err)
	}
	// 策略 Run 单独扩大 Factor 输入窗口，给 20 日与 5 日指标提供足够的真实历史样本。
	var factorParameters struct {
		FactorCodes []string `json:"factor_codes"`
		Symbol      string   `json:"symbol"`
		StartDate   string   `json:"start_date"`
		EndDate     string   `json:"end_date"`
		Limit       int      `json:"limit"`
	}
	if err := json.Unmarshal(strategyParameters.Stages["quant.factor"], &factorParameters); err != nil {
		t.Fatalf("decode strategy Factor parameters: %v", err)
	}
	factorParameters.StartDate = l3SeedStart
	// 该 L3 日期窗口包含 36 个交易日，limit 使用 36 满足完整覆盖；输入准备器的 6->21 提升由单元测试验证。
	factorParameters.Limit = l3SeedBarsCount
	strategyParameters.Stages["quant.factor"], err = json.Marshal(factorParameters)
	if err != nil {
		t.Fatalf("encode expanded strategy Factor parameters: %v", err)
	}
	strategyStageParameters, err := json.Marshal(struct {
		StrategyRef     string `json:"strategy_ref"`
		StrategyVersion uint64 `json:"strategy_version"`
	}{StrategyRef: strategyVersion.StrategyRef, StrategyVersion: strategyVersion.Number})
	if err != nil {
		t.Fatalf("encode strategy Stage parameters: %v", err)
	}
	strategyParameters.Stages["quant.strategy.evaluate"] = strategyStageParameters
	selectedStrategyParameters, err := json.Marshal(strategyParameters)
	if err != nil {
		t.Fatalf("encode selected strategy Run parameters: %v", err)
	}
	strategyRun, err := owner.createRun.CreateRun(principalCtx, researchflowapplication.CreateRunCommand{
		SchemaVersion: "1.0.0", IdempotencyKey: fmt.Sprintf("quant-research-l3-strategy-%d", time.Now().UTC().UnixNano()),
		TemplateRef: "quant.research", TemplateVersion: "1.4.1",
		InputSnapshotRefs: []string{}, Parameters: selectedStrategyParameters,
	})
	if err != nil {
		t.Fatalf("create selected strategy Run: %v", err)
	}
	strategyRunDeadline := time.Now().Add(45 * time.Second)
	var completedStrategyRun researchflowbootstrap.CreateRunResult
	for {
		select {
		case workerErr := <-child.waitDone:
			child.finished = true
			t.Fatalf("Worker OS process exited during selected strategy L3 acceptance: %v\n%s", workerErr, child.output.String())
		default:
		}
		completedStrategyRun, err = owner.getRun.GetRun(principalCtx, strategyRun.Run.RunRef)
		if err != nil {
			t.Fatalf("poll selected strategy Run: %v", err)
		}
		if researchflowdomain.RunStatus(completedStrategyRun.Run.Status).Terminal() {
			break
		}
		if time.Now().After(strategyRunDeadline) {
			t.Fatalf("selected strategy Run %s did not finish; status=%s\n%s",
				strategyRun.Run.RunRef, completedStrategyRun.Run.Status, child.output.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	var strategyStage *researchflowapplication.StageSnapshot
	for index := range completedStrategyRun.Stages {
		stage := &completedStrategyRun.Stages[index]
		if stage.StageCode == "quant.strategy.evaluate" {
			strategyStage = stage
			break
		}
	}
	if strategyStage == nil || strategyStage.Status != string(researchflowdomain.StageSucceeded) || strategyStage.OutputRef == nil {
		t.Fatalf("selected strategy Stage was not executed and persisted: stage=%+v run_status=%s\n%s",
			strategyStage, completedStrategyRun.Run.Status, child.output.String())
	}
	strategyOutputResource, err := stageOutputResources.GetStageOutputResource(ctx, *strategyStage.OutputRef)
	if err != nil {
		t.Fatalf("read persisted strategy Stage Output: %v", err)
	}
	var strategyEvaluation struct {
		RunRef          string `json:"run_ref"`
		StrategyRef     string `json:"strategy_ref"`
		StrategyVersion uint64 `json:"strategy_version"`
		SystemAsOf      string `json:"system_as_of"`
		Status          string `json:"status"`
		RuleResults     []struct {
			RuleID   string `json:"rule_id"`
			ResultID string `json:"result_id"`
			Status   string `json:"status"`
		} `json:"rule_results"`
	}
	if err := json.Unmarshal(strategyOutputResource.Content, &strategyEvaluation); err != nil {
		t.Fatalf("decode persisted strategy evaluation: %v", err)
	}
	if strategyEvaluation.RunRef != strategyRun.Run.RunRef ||
		strategyEvaluation.StrategyRef != strategyVersion.StrategyRef ||
		strategyEvaluation.StrategyVersion != strategyVersion.Number ||
		strategyEvaluation.SystemAsOf != completedStrategyRun.Run.SystemAsOf.UTC().Format(time.RFC3339Nano) ||
		strategyEvaluation.Status != "matched" ||
		len(strategyEvaluation.RuleResults) != 3 {
		t.Fatalf("persisted strategy evaluation does not reference the selected version and all three rules: %+v",
			strategyEvaluation)
	}
	seenFactorResultIDs := make(map[string]bool, len(strategyEvaluation.RuleResults))
	seenRuleIDs := make(map[string]bool, len(strategyEvaluation.RuleResults))
	for _, rule := range strategyEvaluation.RuleResults {
		if rule.Status != "matched" || rule.ResultID == "" {
			t.Fatalf("strategy rule did not consume a real matching Factor Result: %+v", rule)
		}
		seenFactorResultIDs[rule.ResultID] = true
		seenRuleIDs[rule.RuleID] = true
	}
	if len(seenFactorResultIDs) != 3 ||
		!seenRuleIDs["momentum-positive"] ||
		!seenRuleIDs["ma-distance-valid"] ||
		!seenRuleIDs["momentum-20-positive"] {
		t.Fatalf("multi-factor strategy did not use three distinct persisted Factor Results: result_ids=%v rule_ids=%v",
			seenFactorResultIDs, seenRuleIDs)
	}

	// 使用同一真实 Worker 再执行独立 quant.backtest 模板，覆盖 Data 授权快照、
	// 逐日策略评估、模拟账本以及 Stage Output 在 MariaDB 中的持久化回读。
	backtestParameters, err := json.Marshal(map[string]any{
		"symbol": l3SeedSymbol, "start_date": l3SeedStart, "end_date": l3SeedEnd,
		"limit": l3SeedBarsCount, "strategy_ref": strategyVersion.StrategyRef,
		"strategy_version": strategyVersion.Number,
		"config": map[string]any{
			"initial_cash": "100000", "trade_unit": 100,
			"buy_fee_rate": "0.0003", "sell_fee_rate": "0.0003",
			"sell_tax_rate": "0.0005", "slippage_rate": "0.001", "minimum_fee": "5",
		},
	})
	if err != nil {
		t.Fatalf("encode quant.backtest parameters: %v", err)
	}
	backtestRun, err := owner.createRun.CreateRun(principalCtx, researchflowapplication.CreateRunCommand{
		SchemaVersion:  "1.0.0",
		IdempotencyKey: fmt.Sprintf("quant-backtest-l3-%d", time.Now().UTC().UnixNano()),
		TemplateRef:    "quant.backtest", TemplateVersion: "1.0.2",
		InputSnapshotRefs: []string{}, Parameters: backtestParameters,
	})
	if err != nil {
		t.Fatalf("create quant.backtest Run: %v", err)
	}
	if len(backtestRun.Stages) != 1 || backtestRun.Stages[0].StageCode != "quant.backtest" {
		t.Fatalf("quant.backtest Run stages = %+v, want one quant.backtest Stage", backtestRun.Stages)
	}
	backtestDeadline := time.Now().Add(45 * time.Second)
	var completedBacktestRun researchflowbootstrap.CreateRunResult
	for {
		select {
		case workerErr := <-child.waitDone:
			child.finished = true
			t.Fatalf("Worker OS process exited during quant.backtest L3 acceptance: %v\n%s", workerErr, child.output.String())
		default:
		}
		completedBacktestRun, err = owner.getRun.GetRun(principalCtx, backtestRun.Run.RunRef)
		if err != nil {
			t.Fatalf("poll quant.backtest Run: %v", err)
		}
		if researchflowdomain.RunStatus(completedBacktestRun.Run.Status).Terminal() {
			break
		}
		if time.Now().After(backtestDeadline) {
			t.Fatalf("quant.backtest Run %s did not finish; status=%s\n%s",
				backtestRun.Run.RunRef, completedBacktestRun.Run.Status, child.output.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	if completedBacktestRun.Run.Status != string(researchflowdomain.RunSucceeded) || len(completedBacktestRun.Stages) != 1 {
		t.Fatalf("quant.backtest Run status=%s stages=%+v\n%s",
			completedBacktestRun.Run.Status, completedBacktestRun.Stages, child.output.String())
	}
	backtestStage := completedBacktestRun.Stages[0]
	if backtestStage.StageCode != "quant.backtest" ||
		(backtestStage.Status != string(researchflowdomain.StageSucceeded) && backtestStage.Status != string(researchflowdomain.StageDegraded)) ||
		backtestStage.AttemptNo < 1 || backtestStage.OutputRef == nil {
		t.Fatalf("quant.backtest Stage was not executed and persisted: %+v", backtestStage)
	}
	backtestOutputResource, err := stageOutputResources.GetStageOutputResource(ctx, *backtestStage.OutputRef)
	if err != nil {
		t.Fatalf("read persisted quant.backtest Stage Output: %v", err)
	}
	var backtestOutput quantstage.DailyBacktestOutput
	if err := json.Unmarshal(backtestOutputResource.Content, &backtestOutput); err != nil {
		t.Fatalf("decode persisted quant.backtest output: %v", err)
	}
	if backtestOutput.RunRef != backtestRun.Run.RunRef ||
		backtestOutput.StrategyRef != strategyVersion.StrategyRef ||
		backtestOutput.StrategyVersion != strategyVersion.Number ||
		backtestOutput.Symbol != l3SeedSymbol ||
		backtestOutput.StartDate != l3SeedStart || backtestOutput.EndDate != l3SeedEnd ||
		backtestOutput.SystemAsOf != completedBacktestRun.Run.SystemAsOf.UTC().Format(time.RFC3339Nano) ||
		backtestOutput.SnapshotRef == "" || backtestOutput.ManifestFingerprint == "" ||
		backtestOutput.PayloadFingerprint == "" || len(backtestOutput.Result.Daily) == 0 ||
		len(backtestOutput.Result.DecisionOutcomes) != len(backtestOutput.Result.Daily) {
		t.Fatalf("persisted quant.backtest output does not match its Run, strategy and complete daily ledger: %+v", backtestOutput)
	}
	if err := quantstage.ValidateDailyBacktestOutputJSON(backtestOutputResource.Content); err != nil {
		t.Fatalf("persisted quant.backtest output failed production validation: %v", err)
	}

	// 通过正式 Owner Stage Output 读取服务回读，验证 Run 归属、Attempt 关联和原始 Data Snapshot 重新授权。
	backtestDescriptor := quantbootstrap.DailyBacktestOutputDescriptor()
	if len(backtestDescriptor.Entries) != 1 {
		t.Fatalf("daily backtest output descriptor entries = %d, want 1", len(backtestDescriptor.Entries))
	}
	backtestReadPort, err := newResearchflowRunStageOutputReadService(
		owner.getRun, owner.execution.stageOutputReader, backtestDescriptor.Entries[0],
	)
	if err != nil {
		t.Fatalf("create Owner daily backtest Stage Output reader: %v", err)
	}
	backtestReadService, ok := backtestReadPort.(*researchflowRunStageOutputReadService)
	if !ok {
		t.Fatalf("daily backtest Stage Output reader type = %T, want *researchflowRunStageOutputReadService", backtestReadPort)
	}
	backtestReadService.verifyPayload = owner.execution.dailyBarsBacktestAdapter.VerifyPersistedDailyBacktestOutput
	readBack, err := backtestReadPort.ReadStageOutput(principalCtx, backtestRun.Run.RunRef, "quant.backtest")
	if err != nil {
		t.Fatalf("Owner read persisted quant.backtest Stage Output with original Snapshot verification: %v", err)
	}
	if readBack.RunRef != backtestRun.Run.RunRef || readBack.StageCode != "quant.backtest" ||
		readBack.OutputType != backtestDescriptor.Entries[0].OutputType ||
		readBack.SchemaVersion != backtestDescriptor.Entries[0].SchemaVersion ||
		!bytes.Equal(readBack.Payload, backtestOutputResource.Content) {
		t.Fatalf("Owner Stage Output read-back differs from the persisted backtest output: %+v", readBack)
	}

	// 停掉第一代 Worker 后，用生产 ClaimAttempt 模拟旧进程崩溃留下的持久化状态，再由新 OS 进程恢复。
	child.stop(t)
	recoveryRun, err := owner.createRun.CreateRun(principalCtx, researchflowapplication.CreateRunCommand{
		SchemaVersion: "1.0.0", IdempotencyKey: fmt.Sprintf("quant-backtest-recovery-l3-%d", time.Now().UTC().UnixNano()),
		TemplateRef: "quant.backtest", TemplateVersion: "1.0.2",
		InputSnapshotRefs: []string{}, Parameters: backtestParameters,
	})
	if err != nil {
		t.Fatalf("create Worker recovery backtest Run: %v", err)
	}
	if len(recoveryRun.Stages) != 1 || recoveryRun.Stages[0].StageCode != "quant.backtest" {
		t.Fatalf("recovery backtest Run stages = %+v", recoveryRun.Stages)
	}
	recoveryRepository, err := researchflowstorage.NewMySQLRunRepository(db, researchflowstorage.CapacityLimits{
		MaxQueuedRuns: 10, MaxWorkers: 1,
	})
	if err != nil {
		t.Fatalf("create recovery Run Repository: %v", err)
	}
	recoveryStageSnapshot := recoveryRun.Stages[0]
	readyStage := researchflowdomain.Stage{
		Ref: recoveryStageSnapshot.StageRef, RunRef: recoveryStageSnapshot.RunRef,
		Code: recoveryStageSnapshot.StageCode, Status: researchflowdomain.StageReady,
		Version: recoveryStageSnapshot.Version + 1, Required: recoveryStageSnapshot.Required,
		Dependencies:   append([]string(nil), recoveryStageSnapshot.DependencyStageRefs...),
		RetryPolicyRef: recoveryStageSnapshot.RetryPolicyRef, AttemptNo: recoveryStageSnapshot.AttemptNo,
		DiagnosticRefs: append([]string(nil), recoveryStageSnapshot.DiagnosticRefs...),
		ReasonCodes:    append([]string(nil), recoveryStageSnapshot.ReasonCodes...),
	}
	updated, err := recoveryRepository.CompareAndSwapStage(ctx, recoveryStageSnapshot.Version, readyStage)
	if err != nil || !updated {
		t.Fatalf("promote recovery Stage to Ready updated=%v err=%v", updated, err)
	}
	deadWorkerID := fmt.Sprintf("crashed-quant-worker-%d", time.Now().UTC().UnixNano())
	deadAttempt, replayed, err := recoveryRepository.ClaimAttempt(
		ctx, recoveryRun.Run.RunRef, recoveryStageSnapshot.StageRef,
		fmt.Sprintf("crashed-quant-attempt-%d", time.Now().UTC().UnixNano()),
		deadWorkerID, 30*time.Second, 2, 1,
	)
	if err != nil || replayed || deadAttempt.Number != 1 {
		t.Fatalf("seed crashed Worker Attempt=%+v replayed=%v err=%v", deadAttempt, replayed, err)
	}
	// 这条 Lease 代表旧进程突然退出后留在数据库中的执行权；不修改 Run/Stage/Attempt 状态。
	if _, err := db.ExecContext(ctx, `UPDATE researchflow_attempts SET
		lease_expires_at = DATE_FORMAT(DATE_SUB(UTC_TIMESTAMP(6), INTERVAL 1 MINUTE), '%Y-%m-%dT%H:%i:%s.%f000Z')
		WHERE attempt_ref = ?`, deadAttempt.Ref,
	); err != nil {
		t.Fatalf("expire crashed Worker Lease: %v", err)
	}

	recoveryChild := startWorkerBootstrapChild(t, values)
	defer recoveryChild.killIfRunning()
	recoveryChild.waitReady(t)
	recoveryDeadline := time.Now().Add(60 * time.Second)
	var recoveredRun researchflowbootstrap.CreateRunResult
	for {
		select {
		case workerErr := <-recoveryChild.waitDone:
			recoveryChild.finished = true
			t.Fatalf("replacement Worker OS process exited during recovery: %v\n%s", workerErr, recoveryChild.output.String())
		default:
		}
		recoveredRun, err = owner.getRun.GetRun(principalCtx, recoveryRun.Run.RunRef)
		if err != nil {
			t.Fatalf("poll recovered backtest Run: %v", err)
		}
		if researchflowdomain.RunStatus(recoveredRun.Run.Status).Terminal() {
			break
		}
		if time.Now().After(recoveryDeadline) {
			t.Fatalf("replacement Worker did not recover Run %s; status=%s\n%s",
				recoveryRun.Run.RunRef, recoveredRun.Run.Status, recoveryChild.output.String())
		}
		time.Sleep(100 * time.Millisecond)
	}
	if recoveredRun.Run.Status != string(researchflowdomain.RunSucceeded) ||
		len(recoveredRun.Stages) != 1 ||
		recoveredRun.Stages[0].Status != string(researchflowdomain.StageSucceeded) &&
			recoveredRun.Stages[0].Status != string(researchflowdomain.StageDegraded) ||
		recoveredRun.Stages[0].AttemptNo != 2 || recoveredRun.Stages[0].OutputRef == nil {
		t.Fatalf("replacement Worker did not complete the recovered Run with Attempt 2: %+v", recoveredRun)
	}
	expiredAttempt, err := recoveryRepository.GetAttempt(ctx, deadAttempt.Ref)
	if err != nil || expiredAttempt.Status != researchflowdomain.AttemptTimedOut ||
		expiredAttempt.LeaseOwner != "" || expiredAttempt.LeaseExpiresAt != nil {
		t.Fatalf("crashed Worker Attempt was not closed before recovery: %+v err=%v", expiredAttempt, err)
	}
	recoveredOutput, err := stageOutputResources.GetStageOutputResource(ctx, *recoveredRun.Stages[0].OutputRef)
	if err != nil {
		t.Fatalf("read recovered backtest Stage Output: %v", err)
	}
	if err := quantstage.ValidateDailyBacktestOutputJSON(recoveredOutput.Content); err != nil {
		t.Fatalf("recovered backtest Stage Output failed production validation: %v", err)
	}
	recoveredReadBack, err := backtestReadPort.ReadStageOutput(
		principalCtx, recoveryRun.Run.RunRef, "quant.backtest",
	)
	if err != nil {
		t.Fatalf("Owner read recovered backtest Stage Output with original Snapshot verification: %v", err)
	}
	if recoveredReadBack.RunRef != recoveryRun.Run.RunRef ||
		recoveredReadBack.StageCode != "quant.backtest" ||
		!bytes.Equal(recoveredReadBack.Payload, recoveredOutput.Content) {
		t.Fatalf("Owner read-back differs from recovered Stage Output: %+v", recoveredReadBack)
	}
	recoveryChild.stop(t)

	// 使用真实 MariaDB/Redis、Quant Stage、Finalizer 和 Report Projector 验证完整报告持久化。
	// 第二项验证近期 Feed 新闻晚于 Risk 交易日、但早于 Run SystemAsOf 时仍作为事后背景进入报告。
	t.Run("report.research 完整报告生成与授权读回", func(t *testing.T) {
		runReportResearchMariaDBRedisL3(
			t, ctx, shared, db, dataModule, capacity, principalCtx,
			precollectedOrderBookRef, precollectedOrderBookAsOf,
			precollectedLimitPoolRef, precollectedLimitPoolAsOf,
			newsconfig.Config{}, nil, false,
		)
	})

	t.Run("report.research 正向历史 Feed News Evidence 完整报告生成与授权读回", func(t *testing.T) {
		newsConfig := newsFeedStartupConfig(t)
		runReportResearchMariaDBRedisL3(
			t, ctx, shared, db, dataModule, capacity, principalCtx,
			precollectedOrderBookRef, precollectedOrderBookAsOf,
			precollectedLimitPoolRef, precollectedLimitPoolAsOf,
			newsConfig, nil, true,
		)
	})

	// 跨 Run：第二个真实持久化 Run 不得读取 Run A 的 result_id。
	createdB, err := owner.createRun.CreateRun(principalCtx, researchflowapplication.CreateRunCommand{
		SchemaVersion:     "1.0.0",
		IdempotencyKey:    fmt.Sprintf("quant-research-l3-B-%d", time.Now().UTC().UnixNano()),
		TemplateRef:       "quant.research",
		TemplateVersion:   "1.4.1",
		InputSnapshotRefs: []string{},
		Parameters:        parameters,
	})
	if err != nil {
		t.Fatalf("create second real Run: %v", err)
	}
	probeID := resultIDs["quant.risk"]
	assertDenied("跨 Run", createdB.Run.RunRef, probeID)

	// 无关联：格式合法但不属于任何 Stage 的 result_id 必须拒绝。
	unrelatedID := "quant_result:sha256:" + strings.Repeat("0", 64)
	assertDenied("无关联", created.Run.RunRef, unrelatedID)
	var released int
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM quant_access_audit WHERE decision = 'allowed' AND resource_ref = ?`,
		unrelatedID).Scan(&released); err != nil {
		t.Fatalf("count released audit rows for unrelated result: %v", err)
	}
	if released != 0 {
		t.Fatalf("unrelated result was released %d times", released)
	}

	// 伪造 RunRef：空、空白、改写聚合 Ref、合法字符集但不存在。
	for _, forged := range []string{"", "  ", created.Run.RunRef + "-tampered", "run:researchflow:forged-0001"} {
		assertDenied("伪造 RunRef="+forged, forged, probeID)
	}

	// ---- 阶段 2.2 D 组：News Evidence 关联门禁在真实组合根 + 真库上 fail-closed ----
	// quant.research Run 不含 News Evidence Stage，因此任何 Evidence 读取都必须先被
	// Run↔Evidence 关联校验拒绝，绝不触达 News 的 PIT / 当前授权读取内核。
	// 同 Run 可读的正例由 news_evidence_association_test.go 用生产 Validator 自检的
	// feed payload 覆盖；真库正例需要真实 News Feed Run + Evidence PIT 授权 fixture，
	// 属 FLOW-006 前置，如实保留（doc/quant/15）。
	if owner.execution.newsEvidenceReader == nil {
		t.Fatal("生产组合根未装配 newsEvidenceReader")
	}
	newsRequest := newsapp.GetEvidenceRequest{NewsID: "news:sha256:" + strings.Repeat("3", 64)}
	if _, err := owner.execution.readNewsEvidenceForRun(ctx, created.Run.RunRef, newsRequest); !errors.Is(err, newsapp.ErrEvidenceAssociationNotFound) {
		t.Fatalf("无 News Evidence Stage 的 Run 读取应判无关联: %v", err)
	}
	for _, forged := range []string{"", "  ", "run:researchflow:news-forged-0001"} {
		if _, err := owner.execution.readNewsEvidenceForRun(ctx, forged, newsRequest); err == nil {
			t.Fatalf("伪造 News RunRef %q 必须 fail-closed", forged)
		}
	}
	// 前面的 quant.research、策略和回测测试已结束；此时再补充横截面专用日历，
	// 避免改变前面既有 Stage 的 PIT 覆盖率与预期结果。
	seedQuantFactorResearchL3Calendar(t, ctx, db, l3DataStore)
	factorResearchWorker := startWorkerBootstrapChild(t, values)
	defer factorResearchWorker.killIfRunning()
	factorResearchWorker.waitReady(t)

	// ---- 横截面因子研究生产链路：单日与多日期 ----
	// 使用同一个真实 Data Module、MariaDB/Redis Worker 和 Quant Result Repository。
	// 仅使用一个显式证券，预期 Rank IC 样本不足；这仍必须持久化可解释的降级结果，
	// 而不是把“样本不足”误报为 Stage 执行失败或丢弃结果。
	runFactorResearch := func(templateRef, stageCode string, parameters json.RawMessage, series bool) {
		t.Helper()
		createdFactorRun, createErr := owner.createRun.CreateRun(principalCtx, researchflowapplication.CreateRunCommand{
			SchemaVersion:  "1.0.0",
			IdempotencyKey: fmt.Sprintf("factor-research-l3-%s-%d", stageCode, time.Now().UTC().UnixNano()),
			TemplateRef:    templateRef, TemplateVersion: "1.0.0",
			InputSnapshotRefs: []string{}, Parameters: parameters,
		})
		if createErr != nil {
			t.Fatalf("create %s Run: %v", templateRef, createErr)
		}
		if len(createdFactorRun.Stages) != 1 || createdFactorRun.Stages[0].StageCode != stageCode {
			t.Fatalf("%s Run stages = %+v, want only %s", templateRef, createdFactorRun.Stages, stageCode)
		}

		var completed researchflowbootstrap.CreateRunResult
		factorDeadline := time.Now().Add(45 * time.Second)
		for {
			select {
			case workerErr := <-factorResearchWorker.waitDone:
				factorResearchWorker.finished = true
				t.Fatalf("Worker exited during %s acceptance: %v\n%s", templateRef, workerErr, factorResearchWorker.output.String())
			default:
			}
			completed, createErr = owner.getRun.GetRun(principalCtx, createdFactorRun.Run.RunRef)
			if createErr != nil {
				t.Fatalf("poll %s Run: %v", templateRef, createErr)
			}
			if researchflowdomain.RunStatus(completed.Run.Status).Terminal() {
				break
			}
			if time.Now().After(factorDeadline) {
				t.Fatalf("%s Run %s did not finish; status=%s\n%s",
					templateRef, createdFactorRun.Run.RunRef, completed.Run.Status, factorResearchWorker.output.String())
			}
			time.Sleep(50 * time.Millisecond)
		}
		if len(completed.Stages) != 1 {
			t.Fatalf("%s terminal Stage count = %d, want 1", templateRef, len(completed.Stages))
		}
		factorStage := completed.Stages[0]
		if factorStage.StageCode != stageCode || factorStage.AttemptNo < 1 ||
			factorStage.Status != string(researchflowdomain.StageDegraded) || factorStage.OutputRef == nil {
			t.Fatalf("%s Stage must retain its insufficient-sample result: %+v", templateRef, factorStage)
		}

		resource, readErr := stageOutputResources.GetStageOutputResource(ctx, *factorStage.OutputRef)
		if readErr != nil {
			t.Fatalf("read %s Stage Output: %v", templateRef, readErr)
		}
		var resultID string
		if series {
			var output quantstage.FactorResearchSeriesStageOutput
			if err := json.Unmarshal(resource.Content, &output); err != nil {
				t.Fatalf("decode %s Stage Output: %v", templateRef, err)
			}
			if err := quantstage.ValidateFactorResearchSeriesStageOutputJSON(resource.Content); err != nil {
				t.Fatalf("validate %s Stage Output: %v", templateRef, err)
			}
			if output.ResultType != "factor_research_series" || output.BatchSnapshotRef == "" {
				t.Fatalf("%s Stage Output does not reference a batch result: %+v", templateRef, output)
			}
			resultID = output.ResultID
		} else {
			var output quantstage.FactorResearchStageOutput
			if err := json.Unmarshal(resource.Content, &output); err != nil {
				t.Fatalf("decode %s Stage Output: %v", templateRef, err)
			}
			if err := quantstage.ValidateFactorResearchStageOutputJSON(resource.Content); err != nil {
				t.Fatalf("validate %s Stage Output: %v", templateRef, err)
			}
			if output.ResultType != "factor_research" || output.SnapshotRef == "" {
				t.Fatalf("%s Stage Output does not reference a single-date result: %+v", templateRef, output)
			}
			resultID = output.ResultID
		}
		if resultID == "" {
			t.Fatalf("%s Stage Output has no Quant ResultID", templateRef)
		}
		envelope, readErr := readResult(createdFactorRun.Run.RunRef, resultID)
		if readErr != nil {
			t.Fatalf("authorized same-Run read for %s result %s: %v", templateRef, resultID, readErr)
		}
		if envelope.ResultID != resultID || envelope.Payload == nil || envelope.AuthorizationRef == "" {
			t.Fatalf("%s authorized Quant Result envelope is incomplete: %+v", templateRef, envelope)
		}
		payloadJSON, marshalErr := json.Marshal(envelope.Payload)
		if marshalErr != nil {
			t.Fatalf("marshal authorized %s payload: %v", templateRef, marshalErr)
		}
		if series {
			payload, decodeErr := quantresult.DecodeFactorResearchSeriesPayload(payloadJSON)
			if decodeErr != nil {
				t.Fatalf("decode authorized %s payload: %v", templateRef, decodeErr)
			}
			if payload.DecisionCount != 2 || payload.ICSeries != nil || payload.BatchSnapshotRef == "" {
				t.Fatalf("%s payload lost per-date insufficient-sample semantics: %+v", templateRef, payload)
			}
		} else {
			payload, decodeErr := quantresult.DecodeFactorResearchPayload(payloadJSON)
			if decodeErr != nil {
				t.Fatalf("decode authorized %s payload: %v", templateRef, decodeErr)
			}
			if payload.SampleCount > 1 || payload.RankICStatus != "insufficient_sample" || payload.RankIC != nil {
				t.Fatalf("%s payload must preserve one sample and undefined Rank IC: %+v", templateRef, payload)
			}
		}
		runResults, resultsErr := readService.ReadRunResults(principalCtx, createdFactorRun.Run.RunRef)
		if resultsErr != nil || len(runResults) != 1 || runResults[0].ResultID != resultID {
			t.Fatalf("%s Run result discovery = %+v, err=%v; want the single persisted Quant result",
				templateRef, runResults, resultsErr)
		}
	}

	singleParameters, err := json.Marshal(map[string]any{
		"factor_code": "momentum_5d", "group_count": 3,
		"snapshot_request": map[string]any{
			"universe":      map[string]any{"kind": "explicit_symbols", "symbols": []string{l3SeedSymbol}},
			"decision_date": "2026-10-27", "decision_as_of": "2026-10-27T07:00:00Z",
			"history_start_date": "2026-09-25", "forward_return_trading_days": 1,
			"feature_adjustment_basis": "none", "outcome_adjustment_basis": "none",
			"required_fields": []string{"close"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	runFactorResearch("quant.factor.research", quantstage.FactorResearchStageCode, singleParameters, false)

	seriesParameters, err := json.Marshal(map[string]any{
		"factor_code": "momentum_5d", "group_count": 3,
		"snapshot_batch_request": map[string]any{"requests": []any{
			map[string]any{
				"universe":      map[string]any{"kind": "explicit_symbols", "symbols": []string{l3SeedSymbol}},
				"decision_date": "2026-10-27", "decision_as_of": "2026-10-27T07:00:00Z",
				"history_start_date": "2026-09-25", "forward_return_trading_days": 1,
				"feature_adjustment_basis": "none", "outcome_adjustment_basis": "none",
				"required_fields": []string{"close"},
			},
			map[string]any{
				"universe":      map[string]any{"kind": "explicit_symbols", "symbols": []string{l3SeedSymbol}},
				"decision_date": "2026-10-28", "decision_as_of": "2026-10-28T07:00:00Z",
				"history_start_date": "2026-09-25", "forward_return_trading_days": 1,
				"feature_adjustment_basis": "none", "outcome_adjustment_basis": "none",
				"required_fields": []string{"close"},
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	runFactorResearch("quant.factor.research.series", quantstage.FactorResearchSeriesStageCode, seriesParameters, true)

	factorResearchWorker.stop(t)

}

type capturingReportProjector struct {
	delegate researchflowbootstrap.ReportProjector
	mu       sync.Mutex
	err      error
}

func (p *capturingReportProjector) ProjectRunResult(
	ctx context.Context,
	request researchflowapplication.RunResultProjectionRequest,
) (*researchflowapplication.RunResultProjection, error) {
	result, err := p.delegate.ProjectRunResult(ctx, request)
	p.mu.Lock()
	p.err = err
	p.mu.Unlock()
	return result, err
}

func (p *capturingReportProjector) lastError() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}

// seedHistoricalReportFeedNews creates a real News item/Observation/version through
// the News repository transaction, including the source-provided PublishedAt used by PIT.
// This is a synthetic downstream L3 fixture; it does not certify real CNINFO publication data.
func seedHistoricalReportFeedNews(
	t *testing.T, ctx context.Context, db *sql.DB, cfg newsconfig.Config, tradeDate string, systemAsOf time.Time,
) string {
	t.Helper()
	sources := cfg.FeedSources()
	if len(sources) == 0 {
		t.Fatal("positive historical News fixture requires a configured Feed source")
	}
	source := sources[0]
	if source.SourceID == "" || source.EndpointID == "" || source.EndpointPolicy == nil {
		t.Fatalf("configured Feed source is incomplete: %+v", source)
	}
	observedAt := systemAsOf.UTC().Add(-30 * time.Minute)
	retentionUntil := observedAt.Add(24 * time.Hour)
	shanghai := time.FixedZone("Asia/Shanghai", 8*60*60)
	disclosureDay, err := time.ParseInLocation("2006-01-02", tradeDate, shanghai)
	if err != nil {
		t.Fatalf("parse historical Feed disclosure date: %v", err)
	}
	publishedAt := disclosureDay.UTC()
	if publishedAt.After(systemAsOf) {
		t.Fatalf("历史新闻发布时间晚于 Run 截止时间: published_at=%s system_as_of=%s", publishedAt, systemAsOf)
	}
	dateSuffix := strings.ReplaceAll(tradeDate, "-", "")
	newsID := "news_l3_cninfo_" + dateSuffix
	versionID := "news-version-l3-cninfo-" + dateSuffix
	observationID := "news-observation-l3-cninfo-" + dateSuffix
	candidate := newsdomain.NormalizeCandidate(newsdomain.Candidate{
		SourceItemID:  "cninfo-l3-announcement-" + dateSuffix,
		Title:         "招商银行（600036.SH）披露公告",
		RawURL:        "https://www.cninfo.com.cn/new/disclosure/detail?stockCode=600036",
		PublisherName: source.PublisherName, PublisherDomain: source.PublisherDomain,
		PublishedAt: &publishedAt,
	}, observedAt, "")
	content := newsdomain.ContentLayers{
		SourceSummary:       "招商银行（600036.SH）披露公告。",
		SourceSummaryOrigin: newsdomain.ContentOriginFeedSummary,
	}
	fingerprint := newsdomain.BuildVersionFingerprint(candidate, content)
	item := newsdomain.NewsItem{
		ID: newsID, Title: candidate.Title, PublisherName: candidate.PublisherName,
		PublisherDomain: candidate.PublisherDomain, PublishedAt: candidate.PublishedAt,
		Content: content, ContentFingerprint: fingerprint,
		CreatedAt: observedAt, UpdatedAt: observedAt,
	}
	observation := newsdomain.Observation{
		ID: observationID, IdempotencyKey: observationID + "-key",
		NewsID: newsID, SourceID: source.SourceID, ProviderCode: source.ProviderCode,
		EndpointID: source.EndpointID, SourcePolicyVersionID: source.SourcePolicyVersionID,
		EndpointPolicyVersionID:       source.EndpointPolicyVersionID,
		ProviderOutputPolicyRef:       source.ProviderOutputPolicyRef,
		ProviderOutputPolicyVersionID: source.ProviderOutputPolicyVersionID,
		IdentityStatus:                newsdomain.ObservationNew, ObservedAt: observedAt,
		RetentionUntil: retentionUntil, Candidate: candidate,
	}
	version := newsdomain.NewsItemVersion{
		ID: versionID, NewsID: newsID, VersionNo: 1, Fingerprint: fingerprint,
		Title: candidate.Title, PublisherName: candidate.PublisherName,
		PublisherDomain: candidate.PublisherDomain, PublishedAt: candidate.PublishedAt,
		Content: content, ObservedAt: observedAt, ObservationID: observation.ID,
	}
	credentials, err := newsdomain.BuildIdentityCredentials(source.SourceID, candidate.SourceItemID)
	if err != nil {
		t.Fatalf("build historical Feed identity credential: %v", err)
	}
	for index := range credentials {
		credentials[index].NewsID = newsID
		credentials[index].ObservedAt = observedAt
	}
	repository, err := newsstorage.NewMySQLRepository(db)
	if err != nil {
		t.Fatalf("create historical Feed News repository: %v", err)
	}
	if err := repository.WithinIdentityTransaction(ctx, func(tx newsapp.IdentityTransaction) error {
		if err := tx.CreateNewsItem(ctx, item); err != nil {
			return err
		}
		if len(credentials) > 0 {
			if err := tx.SaveIdentityCredentials(ctx, credentials); err != nil {
				return err
			}
		}
		if _, err := tx.AppendObservation(ctx, observation); err != nil {
			return err
		}
		return tx.AppendNewsItemVersion(ctx, version)
	}); err != nil {
		t.Fatalf("persist historical Feed News item/Observation/version: %v", err)
	}

	return newsID
}

func runReportResearchMariaDBRedisL3(
	t *testing.T,
	ctx context.Context,
	shared *serverresources.Resources,
	db *sql.DB,
	dataModule *marketdatabootstrap.Module,
	capacity serverconfig.ResearchflowCapacity,
	principalCtx context.Context,
	precollectedOrderBookRef string,
	precollectedOrderBookAsOf time.Time,
	precollectedLimitPoolRef string,
	precollectedLimitPoolAsOf time.Time,
	newsConfig newsconfig.Config,
	searchProviders newsapp.ProviderSet,
	expectNewsEvidence bool,
) {
	t.Helper()
	newsRepository, err := newsmodulebootstrap.NewRepository(db)
	if err != nil {
		t.Fatalf("create report L3 News Repository: %v", err)
	}
	execution, err := newResearchflowCompositionWithSearchProviderSet(
		ctx, shared, newsRepository, newsConfig, capacity, dataModule, searchProviders,
	)
	if err != nil {
		t.Fatalf("create report L3 Researchflow execution composition: %v", err)
	}
	owner, err := newResearchflowOwnerCompositionFromExecution(execution, 90*time.Second)
	if err != nil {
		t.Fatalf("create report L3 Owner composition: %v", err)
	}
	if owner.execution.projector == nil {
		t.Fatal("report.research composition has no production Report Projector")
	}
	projectorCapture := &capturingReportProjector{delegate: owner.execution.projector}
	owner.execution.projector = projectorCapture
	if err := owner.publishWorkflowTemplate(ctx); err != nil {
		t.Fatalf("publish report L3 workflow templates: %v", err)
	}
	if expectNewsEvidence {
		// News 窗口按 Run 创建时的 SystemAsOf 向前取三天，与 Risk 的历史 trade_date 无关。
		// 用最近一个完整的上海自然日作为正向夹具，另放一条窗口外新闻验证日期过滤。
		shanghai := time.FixedZone("Asia/Shanghai", 8*60*60)
		now := time.Now()
		feedSystemAsOf := now.UTC()
		feedDisclosureDate := now.In(shanghai).AddDate(0, 0, -1).Format("2006-01-02")
		seedHistoricalReportFeedNews(t, ctx, db, newsConfig, feedDisclosureDate, feedSystemAsOf)
		parsedDisclosureDate, parseErr := time.ParseInLocation("2006-01-02", feedDisclosureDate, shanghai)
		if parseErr != nil {
			t.Fatalf("parse positive historical Feed date: %v", parseErr)
		}
		oldDisclosureDate := parsedDisclosureDate.AddDate(0, 0, -4).Format("2006-01-02")
		seedHistoricalReportFeedNews(t, ctx, db, newsConfig, oldDisclosureDate, feedSystemAsOf)
	}
	reportTemplateVersion := ""
	for _, summary := range owner.execution.workflowSet.TemplateSummaries() {
		if summary.Ref == "report.research" && summary.OutputKind == "complete_report" {
			reportTemplateVersion = summary.Version
			break
		}
	}
	if reportTemplateVersion == "" {
		t.Fatal("production WorkflowSet does not expose the current report.research template as complete_report")
	}

	// CreateRun 参数预处理在 Run 创建前冻结 News 输入；无 Provider 时为空，
	// 正向夹具则执行一次确定性在线检索并持久化候选。报告 Stage 只消费冻结的 NewsIDs，不临时补搜。
	parameters, err := os.ReadFile("../../../doc/researchflow/golden/quant-research-parameters-2.0.0.golden.json")
	if err != nil {
		t.Fatalf("read report L3 Quant 2.0.0 parameters: %v", err)
	}
	created, err := owner.createRun.CreateRun(principalCtx, researchflowapplication.CreateRunCommand{
		SchemaVersion: "1.0.0", IdempotencyKey: fmt.Sprintf("report-research-l3-%d", time.Now().UTC().UnixNano()),
		TemplateRef: "report.research", TemplateVersion: reportTemplateVersion,
		InputSnapshotRefs: []string{}, Parameters: parameters,
	})
	if err != nil {
		t.Fatalf("create report.research Run: %v", err)
	}
	if len(created.Stages) != 5 {
		t.Fatalf("report.research created %d Stages, want 5", len(created.Stages))
	}
	// 复用前一个 Run 已持久化且早于当前 Run.SystemAsOf 的 PIT 快照。
	// 不为同一证券/交易日重复采集或伪造第二份相同事实。
	if precollectedOrderBookRef == "" || !precollectedOrderBookAsOf.Before(created.Run.SystemAsOf) {
		t.Fatalf("report L3 order-book snapshot is not reusable PIT evidence: ref=%q as_of=%s run_as_of=%s",
			precollectedOrderBookRef, precollectedOrderBookAsOf, created.Run.SystemAsOf)
	}
	if precollectedLimitPoolRef == "" || !precollectedLimitPoolAsOf.Before(created.Run.SystemAsOf) {
		t.Fatalf("report L3 limit-pool snapshot is not reusable PIT evidence: ref=%q as_of=%s run_as_of=%s",
			precollectedLimitPoolRef, precollectedLimitPoolAsOf, created.Run.SystemAsOf)
	}

	quantPrincipal := &platformsecurity.Principal{
		Kind: platformsecurity.IdentityService, AuthMethod: platformsecurity.AuthMethodServiceBearer,
		Subject: quantbootstrap.QuantServicePrincipalRef, Scopes: []string{quantbootstrap.QuantDataReadScope},
	}
	component, err := newResearchflowRuntimeComponent(ctx, owner.execution, capacity, 1, quantPrincipal)
	if err != nil {
		t.Fatalf("create in-process report L3 Worker Runtime: %v", err)
	}
	if err := component.Start(ctx); err != nil {
		t.Fatalf("start report L3 Worker Runtime: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer stopCancel()
		if err := component.Stop(stopCtx); err != nil {
			t.Errorf("stop report L3 Worker Runtime: %v", err)
		}
	})

	deadline := time.Now().Add(45 * time.Second)
	var loaded researchflowbootstrap.CreateRunResult
	for {
		loaded, err = owner.getRun.GetRun(principalCtx, created.Run.RunRef)
		if err != nil {
			t.Fatalf("poll report L3 Run: %v", err)
		}
		if researchflowdomain.RunStatus(loaded.Run.Status).Terminal() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("report L3 Run did not finalize; status=%s", loaded.Run.Status)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(loaded.Stages) != 5 {
		t.Fatalf("terminal report L3 Run has %d Stages, want 5", len(loaded.Stages))
	}
	for _, stage := range loaded.Stages {
		t.Logf("report L3 Stage: code=%s status=%s reasons=%v output_ref=%v",
			stage.StageCode, stage.Status, stage.ReasonCodes, stage.OutputRef)
		if !researchflowdomain.StageStatus(stage.Status).Terminal() || stage.OutputRef == nil {
			t.Fatalf("report L3 Stage %s did not persist a terminal output: %+v", stage.StageCode, stage)
		}
	}

	stageOutputResources := newResearchflowStageOutputResourceReaderForTest(t, db)
	var prepareEvidenceStage *researchflowapplication.StageSnapshot
	for index := range loaded.Stages {
		switch loaded.Stages[index].StageCode {
		case newsstage.PrepareEvidenceStageCode:
			prepareEvidenceStage = &loaded.Stages[index]
		case newsstage.CollectFeedsStageCode:
			t.Fatal("report.research must not execute the Feed collection Stage")
		}
	}
	if prepareEvidenceStage == nil || prepareEvidenceStage.OutputRef == nil {
		t.Fatal("report L3 Run has no persisted News Prepare Evidence Stage output")
	}
	preparedResource, err := stageOutputResources.GetStageOutputResource(ctx, *prepareEvidenceStage.OutputRef)
	if err != nil {
		t.Fatalf("read report L3 prepared News Evidence output: %v", err)
	}
	var preparedEvidence newsstage.PreparedEvidenceOutput
	if err := json.Unmarshal(preparedResource.Content, &preparedEvidence); err != nil {
		t.Fatalf("decode report L3 prepared News Evidence output: %v", err)
	}
	if expectNewsEvidence {
		if preparedEvidence.Status != "success" || preparedEvidence.FeedNewsCount != 1 ||
			len(preparedEvidence.NewsIDs) != 1 || preparedEvidence.SearchStatus != string(newsdomain.SearchSkipped) ||
			preparedEvidence.SearchFailureCode != "" || preparedEvidence.SearchCandidateCount != 0 ||
			preparedEvidence.SearchIngestedCount != 0 || preparedEvidence.SearchIngestFailedCount != 0 {
			t.Fatalf("positive historical report L3 must use only pre-cutoff Feed Evidence: %+v", preparedEvidence)
		}
	} else if preparedEvidence.Status != "empty" || preparedEvidence.FeedNewsCount != 0 ||
		len(preparedEvidence.NewsIDs) != 0 || preparedEvidence.SearchStatus != string(newsdomain.SearchSkipped) ||
		!containsString(preparedEvidence.Diagnostics, "news_online_search_skipped") {
		t.Fatalf("report L3 should freeze an explicit no-news input without fabricating evidence: %+v", preparedEvidence)
	}
	if loaded.Run.Status != string(researchflowdomain.RunPartial) {
		t.Fatalf("report L3 Run status=%s, want partial because Quant inputs are incomplete under the independent-stage policy; prepared News Evidence=%+v; stages=%+v",
			loaded.Run.Status, preparedEvidence, loaded.Stages)
	}

	// 风险结果必须继续引用既有 PIT 快照，而不是在报告 Run 中重复采集。
	var riskStage *researchflowapplication.StageSnapshot
	for index := range loaded.Stages {
		if loaded.Stages[index].StageCode == "quant.risk" {
			riskStage = &loaded.Stages[index]
			break
		}
	}
	if riskStage == nil || riskStage.OutputRef == nil {
		t.Fatal("report L3 Run has no persisted quant.risk output")
	}
	riskResource, err := stageOutputResources.GetStageOutputResource(ctx, *riskStage.OutputRef)
	if err != nil {
		t.Fatalf("read report L3 risk Stage output: %v", err)
	}
	var riskPayload quantstage.RiskOutput
	if err := json.Unmarshal(riskResource.Content, &riskPayload); err != nil {
		t.Fatalf("decode report L3 risk Stage output: %v", err)
	}
	if riskPayload.Status != "pass" || riskPayload.ResultStatus != "completed" ||
		len(riskPayload.InputRefs) != 6 ||
		riskPayload.InputRefs[2] != precollectedOrderBookRef ||
		riskPayload.InputRefs[4] != precollectedLimitPoolRef {
		t.Fatalf("report L3 risk did not reuse the authorized PIT snapshots: %+v", riskPayload)
	}

	record, err := owner.getRunResult.GetRunResult(principalCtx, created.Run.RunRef)
	if err != nil {
		t.Fatalf("authorized report L3 read-back: %v; result_ref=%v; projection_error=%v",
			err, loaded.Run.ResultRef, projectorCapture.lastError())
	}
	// 用全新 Repository 实例模拟 Server 进程重启，确认 MariaDB 中的完整报告正文可原样读回。
	freshRunRepository, err := researchflowstorage.NewMySQLRunRepository(db, researchflowstorage.CapacityLimits{
		MaxQueuedRuns: capacity.MaxQueuedRuns, MaxWorkers: capacity.MaxWorkers,
	})
	if err != nil {
		t.Fatalf("create fresh Run Repository for report restart read-back: %v", err)
	}
	freshRecord, err := freshRunRepository.GetRunResult(ctx, created.Run.RunRef)
	if err != nil {
		t.Fatalf("read persisted report after Repository recreation: %v", err)
	}
	if freshRecord.RunRef != record.RunRef || freshRecord.ResultRef != record.ResultRef ||
		freshRecord.SchemaVersion != record.SchemaVersion || !bytes.Equal(freshRecord.Payload, record.Payload) {
		t.Fatalf("report read after Repository recreation changed its identity or payload: before=%+v after=%+v",
			record, freshRecord)
	}
	if record.RunRef != created.Run.RunRef || record.ResultRef == "" || record.SchemaVersion != "2.6.0" {
		t.Fatalf("persisted report identity = %+v", record)
	}
	var payload struct {
		SchemaVersion string `json:"schema_version"`
		RunRef        string `json:"run_ref"`
		Sources       struct {
			QuantResultRefs []string `json:"quant_result_refs"`
			EvidenceRefs    []string `json:"evidence_refs"`
			ClaimRefs       []string `json:"claim_refs"`
		} `json:"sources"`
		NewsItems []struct {
			NewsID        string     `json:"news_id"`
			PublishedAt   *time.Time `json:"published_at"`
			PublishedDate string     `json:"published_date"`
		} `json:"news_items"`
		Conclusion struct {
			Actionability      string   `json:"actionability"`
			DataStatus         string   `json:"data_status"`
			DegradeReasons     []string `json:"degrade_reasons"`
			NewsConclusionRefs []string `json:"news_conclusion_refs"`
		} `json:"conclusion"`
		ExplanationStatus string `json:"explanation_status"`
		RiskDecision      struct {
			Status string `json:"status"`
		} `json:"risk_decision"`
		Limitations []string `json:"limitations"`
	}
	if err := json.Unmarshal(record.Payload, &payload); err != nil {
		t.Fatalf("decode persisted report L3 payload: %v", err)
	}
	if payload.SchemaVersion != "2.6.0" || payload.RunRef != created.Run.RunRef ||
		len(payload.Sources.QuantResultRefs) != 4 ||
		payload.RiskDecision.Status != "pass" || payload.ExplanationStatus != "unconfigured" {
		t.Fatalf("unexpected persisted report L3 identity or Quant/Risk content: %+v", payload)
	}
	if expectNewsEvidence {
		// 新闻发布时间晚于 Risk 交易日，但早于 Run SystemAsOf；它应保留为事后背景证据。
		if len(preparedEvidence.NewsIDs) != 1 || len(payload.Sources.EvidenceRefs) != 1 ||
			len(payload.Sources.ClaimRefs) == 0 || len(payload.Conclusion.NewsConclusionRefs) == 0 ||
			len(payload.NewsItems) != 1 || payload.NewsItems[0].NewsID != preparedEvidence.NewsIDs[0] ||
			payload.NewsItems[0].PublishedAt == nil || payload.NewsItems[0].PublishedDate != "" ||
			containsString(payload.Conclusion.DegradeReasons, "news_evidence_not_pit_visible") {
			t.Fatalf("Feed News before Run cutoff must materialize even when later than Risk trade date: prepared=%+v payload=%+v", preparedEvidence, payload)
		}
	} else if len(payload.Sources.EvidenceRefs) != 0 || len(payload.Sources.ClaimRefs) != 0 ||
		len(payload.Conclusion.NewsConclusionRefs) != 0 {
		t.Fatalf("no-news report L3 must not fabricate Evidence, Claim or News Conclusion refs: %+v", payload.Sources)
	}
	if payload.Conclusion.DataStatus != "degraded" || payload.Conclusion.Actionability != "research_only" ||
		!containsString(payload.Conclusion.DegradeReasons, "quant_step_not_succeeded:indicator") ||
		!containsString(payload.Conclusion.DegradeReasons, "quant_step_not_succeeded:trend") ||
		!containsString(payload.Conclusion.DegradeReasons, "result_not_completed") {
		t.Fatalf("incomplete Quant inputs must be disclosed without blocking report persistence: %+v", payload.Conclusion)
	}
	if !expectNewsEvidence && !containsString(payload.Conclusion.DegradeReasons, "news_conclusions_missing") {
		t.Fatalf("no-news report L3 must disclose missing News conclusions: %+v", payload.Conclusion)
	}
}
