package bootstrap

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	mysql "github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"

	marketdatabootstrap "example.com/stock-analysis-flow/internal/marketdata/bootstrap"
	marketdataconfig "example.com/stock-analysis-flow/internal/marketdata/config"
	marketdatarepository "example.com/stock-analysis-flow/internal/marketdata/repository"
	newsstorage "example.com/stock-analysis-flow/internal/news/adapters/storage"
	newsapp "example.com/stock-analysis-flow/internal/news/app"
	newsmodulebootstrap "example.com/stock-analysis-flow/internal/news/bootstrap"
	newsconfig "example.com/stock-analysis-flow/internal/news/config"
	newsdomain "example.com/stock-analysis-flow/internal/news/domain"
	newsstage "example.com/stock-analysis-flow/internal/news/stage"
	platformauth "example.com/stock-analysis-flow/internal/platform/authorization"
	platformhttpclient "example.com/stock-analysis-flow/internal/platform/httpclient"
	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
	platformstorage "example.com/stock-analysis-flow/internal/platform/storage"
	quantapplication "example.com/stock-analysis-flow/internal/quant/application"
	quantbootstrap "example.com/stock-analysis-flow/internal/quant/bootstrap"
	quantresult "example.com/stock-analysis-flow/internal/quant/result"
	quantstage "example.com/stock-analysis-flow/internal/quant/stage"
	quantstorage "example.com/stock-analysis-flow/internal/quant/storage"
	researchflowapplication "example.com/stock-analysis-flow/internal/researchflow/application"
	researchflowbootstrap "example.com/stock-analysis-flow/internal/researchflow/bootstrap"
	researchflowdomain "example.com/stock-analysis-flow/internal/researchflow/domain"
	serverconfig "example.com/stock-analysis-flow/internal/server/config"
	serverresources "example.com/stock-analysis-flow/internal/server/resources"
)

const quantResearchL3TestEnv = "QUANT_RESEARCH_MARIADB_REDIS_L3_TEST"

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
	seedQuantResearchL3(t, ctx, l3DataStore)
	// UpsertBars stamps revisions with UTC_TIMESTAMP(6) and the PIT reader rewrites
	// SystemObservedAt to that recorded_at. Give the clock a clear margin so the Run
	// system_as_of (used as the PIT cutoff) is strictly after the seeded revisions.
	time.Sleep(2 * time.Second)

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
			summary.Version == quantResearchWorkflowTemplateVersion {
			templateFound = true
			break
		}
	}
	if !templateFound {
		t.Fatal("production WorkflowSet does not contain current quant.research template version")
	}

	parameters, err := os.ReadFile("../../../doc/researchflow/golden/quant-research-parameters-1.0.0.golden.json")
	if err != nil {
		t.Fatalf("read quant.research golden: %v", err)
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
		TemplateRef:    "quant.research", TemplateVersion: quantResearchWorkflowTemplateVersion,
		InputSnapshotRefs: []string{}, Parameters: parameters,
	})
	if err != nil {
		t.Fatalf("create quant.research Run: %v", err)
	}
	if len(created.Stages) != 4 {
		t.Fatalf("created quant.research Stage count = %d, want 4", len(created.Stages))
	}
	for _, code := range []string{"quant.sma20", "quant.factor", "quant.trend", "quant.risk"} {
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
	// 盘口与涨跌停都走 A 方案：Worker 执行前预采集，快照时点严格早于 Run.SystemAsOf，
	// Risk Stage 在评估时点按 as-of 复用，并由读取侧自行签发授权。
	precollectedOrderBookRef, precollectedOrderBookAsOf := seedQuantResearchL3OrderBook(
		t, ctx, l3DataStore, l3SeedRiskTradeDate, created.Run.SystemAsOf,
	)
	if !precollectedOrderBookAsOf.Before(created.Run.SystemAsOf) {
		t.Fatalf("precollected order-book as-of %s must precede Run system_as_of %s",
			precollectedOrderBookAsOf, created.Run.SystemAsOf)
	}
	// 涨跌停同样走 A 方案：Worker 执行前预采集，快照时点严格早于 Run.SystemAsOf，
	// Risk Stage 在评估时点按 as-of 复用，并由读取侧自行签发授权。
	precollectedLimitPoolRef, precollectedLimitPoolAsOf := seedQuantResearchL3LimitPool(
		t, ctx, l3DataStore, l3SeedSymbol, l3SeedRiskTradeDate, created.Run.SystemAsOf,
	)
	if !precollectedLimitPoolAsOf.Before(created.Run.SystemAsOf) {
		t.Fatalf("precollected limit-pool as-of %s must precede Run system_as_of %s",
			precollectedLimitPoolAsOf, created.Run.SystemAsOf)
	}
	loaded, err := owner.getRun.GetRun(principalCtx, created.Run.RunRef)
	if err != nil {
		t.Fatalf("read persisted quant.research Run: %v", err)
	}

	if loaded.Run.Status != string(researchflowdomain.RunCreated) || len(loaded.Stages) != 4 {
		t.Fatalf("persisted Run shape: status=%s stages=%d", loaded.Run.Status, len(loaded.Stages))
	}
	for _, stage := range loaded.Stages {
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

	if len(loaded.Stages) != 4 {
		t.Fatalf("terminal Run has %d Stages, want 4", len(loaded.Stages))
	}
	for _, stage := range loaded.Stages {
		if !researchflowdomain.StageStatus(stage.Status).Terminal() {
			t.Fatalf("Stage %s did not reach a terminal state: %s", stage.StageCode, stage.Status)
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
		"quant.sma20":  string(researchflowdomain.StageDegraded),
		"quant.factor": string(researchflowdomain.StageSucceeded),
		"quant.trend":  string(researchflowdomain.StageSucceeded),
		"quant.risk":   string(researchflowdomain.StageSucceeded),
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

	// ---- 阶段 2.2 C 组：生产授权读取链端到端贯通 ----
	// 组合根早已装配 quantResultReader（researchflow_execution_composition.go），但此前
	// 没有任何生产消费者。以下经唯一领域入口 readQuantResultForRun，在真实 MariaDB 上
	// 贯通 GetResult → Run/Stage 关联校验 → 当前策略 FOR UPDATE 护栏 → 不可变结果读取。
	// 不新增 HTTP 端点、不绕过 Worker 可信身份、不放宽任何门禁。
	if owner.execution.quantResultReader == nil {
		t.Fatal("生产组合根未装配 quantResultReader")
	}
	resultPolicyStore, err := quantstorage.NewMySQLResultAccessPolicyStore(db)
	if err != nil {
		t.Fatalf("create Quant result access policy store: %v", err)
	}
	resultPolicyManager, err := quantapplication.NewResultAccessPolicyManager(resultPolicyStore)
	if err != nil {
		t.Fatalf("create Quant result access policy manager: %v", err)
	}
	policyState, err := resultPolicyManager.Current(ctx)
	if err != nil {
		t.Fatalf("read current Quant result access policy: %v", err)
	}
	if policyState.Enabled || policyState.Version != 0 {
		t.Fatalf("L3 隔离库应为 fail-closed 引导态: %+v", policyState)
	}

	readResult := func(runRef, resultID string) (quantresult.Envelope, error) {
		return owner.execution.readQuantResultForRun(ctx, runRef, resultID)
	}
	assertDenied := func(label, runRef, resultID string) {
		t.Helper()
		envelope, readErr := readResult(runRef, resultID)
		if readErr == nil || envelope.ResultID != "" || envelope.AuthorizationRef != "" {
			t.Fatalf("%s: 期望 fail-closed，实际 envelope=%+v err=%v", label, envelope, readErr)
		}
	}

	// 从四份真实 Stage Output 提取 result_id，并确认 Stage 已登记关联规格。
	resultIDs := make(map[string]string, len(stagesByCode))
	for code, stage := range stagesByCode {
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

	// 修复前失败证据：策略未发布时读取必须在当前策略门禁处 fail-closed。
	probeID := resultIDs["quant.risk"]
	assertDenied("策略未发布", created.Run.RunRef, probeID)

	// 由可信 Owner 用例启用既有门禁（不是放宽门禁）。
	policyState, err = resultPolicyManager.Publish(ctx, "owner", policyState.Version)
	if err != nil {
		t.Fatalf("publish Quant result access policy: %v", err)
	}
	if !policyState.Enabled || policyState.Snapshot == nil {
		t.Fatalf("published policy is not enabled with a snapshot: %+v", policyState)
	}

	// 1) 同 Run 关联可读：四 Stage 的 result_id 均返回完整 Envelope 与 allowed 审计。
	for code, id := range resultIDs {
		envelope, readErr := readResult(created.Run.RunRef, id)
		if readErr != nil {
			t.Fatalf("同 Run 授权读取 %s(%s) 失败: %v", code, id, readErr)
		}
		if envelope.ResultID != id || envelope.AuthorizationRef == "" || envelope.Payload == nil {
			t.Fatalf("同 Run %s Envelope 不完整: %+v", code, envelope)
		}
		var decision, reason string
		if err := db.QueryRowContext(ctx,
			`SELECT decision, reason_code FROM quant_access_audit WHERE run_ref = ? AND resource_ref = ? ORDER BY audit_id DESC LIMIT 1`,
			created.Run.RunRef, id).Scan(&decision, &reason); err != nil {
			t.Fatalf("read allowed audit for %s: %v", code, err)
		}
		if decision != "allowed" || reason != "result_released" {
			t.Fatalf("%s audit = %s/%s, want allowed/result_released", code, decision, reason)
		}
	}

	// ---- 阶段 2.3：Server 结果读取链在真实组合根 + 真库上贯通 ----
	// 复用 2.2 已装配的 Stage Output Reader 与 GetResult，经 Run 的已授权 Stage
	// 集合发现 result_id，再读取受限投影；HTTP 层只做 DTO 投影，不访问 Repository。
	if owner.execution.stageOutputReader == nil || owner.execution.quantResultsForRun == nil {
		t.Fatal("生产组合根未装配 Quant Run 结果发现用例")
	}
	stageSlice := make([]researchflowbootstrap.RunStageSnapshot, 0, len(stagesByCode))
	for _, stage := range stagesByCode {
		stageSlice = append(stageSlice, researchflowbootstrap.RunStageSnapshot{
			RunRef: stage.RunRef, StageRef: stage.StageRef, StageCode: stage.StageCode,
			Status: stage.Status, OutputRef: stage.OutputRef, QualitySummaryRef: stage.QualitySummaryRef,
		})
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
	// 跨 Run 的 Stage 集合必须在发现阶段被完整性门禁拒绝，不触达结果读取。
	if _, crossErr := owner.execution.quantResultsForRun.Execute(
		ctx, "run:researchflow:forged-l3", quantRunStageSnapshots(created.Run.RunRef, stageSlice),
	); crossErr == nil {
		t.Fatal("2.3 跨 Run Stage 集合必须 fail-closed")
	}

	// 停掉 Worker，避免它认领下面创建的第二个 Run 并引入非确定性输出。
	child.stop(t)

	// 先用真实 MariaDB/Redis、真实 Quant Stage 和真实 Finalizer 跑通完整报告。
	// News Feed Stage 使用明确的空结果测试执行器：本项只验证无新闻时的降级报告，
	// 不把测试数据冒充真实新闻源；真实 Feed 源另属 P1-11 第二档。
	t.Run("report.research 完整报告生成与授权读回", func(t *testing.T) {
		runReportResearchMariaDBRedisL3(
			t, ctx, shared, db, dataModule, capacity, principalCtx,
			precollectedOrderBookRef, precollectedOrderBookAsOf,
			precollectedLimitPoolRef, precollectedLimitPoolAsOf,
		)
	})

	// 2) 跨 Run fail-closed：第二个真实持久化的 Run + Run A 的合法 result_id。
	createdB, err := owner.createRun.CreateRun(principalCtx, researchflowapplication.CreateRunCommand{
		SchemaVersion:     "1.0.0",
		IdempotencyKey:    fmt.Sprintf("quant-research-l3-B-%d", time.Now().UTC().UnixNano()),
		TemplateRef:       "quant.research",
		TemplateVersion:   quantResearchWorkflowTemplateVersion,
		InputSnapshotRefs: []string{},
		Parameters:        parameters,
	})
	if err != nil {
		t.Fatalf("create second real Run: %v", err)
	}
	assertDenied("跨 Run", createdB.Run.RunRef, probeID)

	// 3) 无关联 fail-closed：格式合法但不属于任何 Stage 的 result_id，且底层结果零读取。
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

	// 4) 伪造 RunRef fail-closed：空、空白、改写聚合 Ref、合法字符集但不存在。
	for _, forged := range []string{"", "  ", created.Run.RunRef + "-tampered", "run:researchflow:forged-0001"} {
		assertDenied("伪造 RunRef="+forged, forged, probeID)
	}

	// 5) 撤销竞态 fail-closed：读护栏持有 policy head 行锁期间 revoke 无法插入；
	// 释放后策略已 Disabled，后续读取不得返回 Envelope。只证明阻塞，不断言调度时序。
	var guard quantapplication.ResultAccessPolicyReadGuard = resultPolicyStore
	locked := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseRead := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseRead()
	readDone := make(chan error, 1)
	go func() {
		readDone <- guard.WithCurrentResultAccessPolicy(ctx, func(state quantapplication.ResultAccessPolicyState) error {
			if !state.Enabled || state.Version != policyState.Version {
				return errors.New("policy drifted inside the active read guard")
			}
			close(locked)
			<-release
			return nil
		})
	}()
	select {
	case <-locked:
	case <-time.After(5 * time.Second):
		t.Fatal("read guard did not enter its callback")
	}
	revokeDone := make(chan error, 1)
	go func() {
		_, revokeErr := resultPolicyManager.Revoke(ctx, "owner", policyState.Version)
		revokeDone <- revokeErr
	}()
	select {
	case revokeErr := <-revokeDone:
		t.Fatalf("revoke linearized inside an active read guard: %v", revokeErr)
	case <-time.After(300 * time.Millisecond):
	}
	// 释放前用不加锁的裸读复核：护栏仍活跃时 revoke 不得提交新版本或审计行。
	// 只依赖 FOR UPDATE 的线性化语义，不依赖"revoke 跑得慢"这种时序假象——移除
	// guard 行锁的变异会在这里观测到已提交的 revoke，从而让测试失败。
	var headVersion uint64
	if err := db.QueryRowContext(ctx,
		`SELECT current_version FROM quant_result_access_policy_head WHERE policy_type = 'quant_result_access' AND policy_ref = 'quant-result-access'`,
	).Scan(&headVersion); err != nil {
		t.Fatalf("read policy head while read guard active: %v", err)
	}
	if headVersion != policyState.Version {
		t.Fatalf("revoke committed policy version %d while the read guard was active (want %d)", headVersion, policyState.Version)
	}
	var revokeAudits int
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM quant_policy_admin_audit WHERE action = 'revoke'`,
	).Scan(&revokeAudits); err != nil {
		t.Fatalf("read policy admin audit while read guard active: %v", err)
	}
	if revokeAudits != 0 {
		t.Fatalf("revoke wrote %d admin audit rows while the read guard was active", revokeAudits)
	}
	releaseRead()
	if err := <-readDone; err != nil {
		t.Fatalf("read guard: %v", err)
	}
	if err := <-revokeDone; err != nil {
		t.Fatalf("revoke: %v", err)
	}
	assertDenied("撤销后读取", created.Run.RunRef, probeID)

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
}

func precollectReportResearchNewsEvidence(
	t *testing.T,
	ctx context.Context,
	owner *researchflowOwnerComposition,
	capacity serverconfig.ResearchflowCapacity,
	principalCtx context.Context,
	db *sql.DB,
) (map[string]struct{}, time.Time) {
	t.Helper()
	created, err := owner.createRun.CreateRun(principalCtx, researchflowapplication.CreateRunCommand{
		SchemaVersion:  "1.0.0",
		IdempotencyKey: fmt.Sprintf("report-research-news-pit-preflight-%d", time.Now().UTC().UnixNano()),
		TemplateRef:    "news.feed_collection", TemplateVersion: "2.0.0",
		InputSnapshotRefs: []string{}, Parameters: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("create preflight News Feed Run: %v", err)
	}
	quantPrincipal := &platformsecurity.Principal{
		Kind: platformsecurity.IdentityService, AuthMethod: platformsecurity.AuthMethodServiceBearer,
		Subject: quantbootstrap.QuantServicePrincipalRef, Scopes: []string{quantbootstrap.QuantDataReadScope},
	}
	component, err := newResearchflowRuntimeComponent(ctx, owner.execution, capacity, 1, quantPrincipal)
	if err != nil {
		t.Fatalf("create preflight News Feed Worker Runtime: %v", err)
	}
	if err := component.Start(ctx); err != nil {
		t.Fatalf("start preflight News Feed Worker Runtime: %v", err)
	}
	stopped := false
	defer func() {
		if stopped {
			return
		}
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer stopCancel()
		if err := component.Stop(stopCtx); err != nil {
			t.Errorf("stop preflight News Feed Worker Runtime: %v", err)
		}
	}()
	deadline := time.Now().Add(45 * time.Second)
	var loaded researchflowbootstrap.CreateRunResult
	for {
		loaded, err = owner.getRun.GetRun(principalCtx, created.Run.RunRef)
		if err != nil {
			t.Fatalf("poll preflight News Feed Run: %v", err)
		}
		if researchflowdomain.RunStatus(loaded.Run.Status).Terminal() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("preflight News Feed Run did not finalize; status=%s", loaded.Run.Status)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if loaded.Run.Status != string(researchflowdomain.RunSucceeded) {
		t.Fatalf("preflight News Feed Run status=%s, want succeeded; stages=%+v", loaded.Run.Status, loaded.Stages)
	}
	var feedStage *researchflowapplication.StageSnapshot
	for index := range loaded.Stages {
		if loaded.Stages[index].StageCode == newsstage.CollectFeedsStageCode {
			feedStage = &loaded.Stages[index]
			break
		}
	}
	if feedStage == nil || feedStage.OutputRef == nil {
		t.Fatal("preflight News Feed Run has no persisted Feed Stage output")
	}
	stageOutputResources := newResearchflowStageOutputResourceReaderForTest(t, db)
	resource, err := stageOutputResources.GetStageOutputResource(ctx, *feedStage.OutputRef)
	if err != nil {
		t.Fatalf("read preflight News Feed Stage output: %v", err)
	}
	var payload newsstage.FeedCollectionOutput
	if err := json.Unmarshal(resource.Content, &payload); err != nil {
		t.Fatalf("decode preflight News Feed Stage output: %v", err)
	}
	if payload.IngestedCount == 0 {
		t.Fatalf("preflight News Feed Run ingested no Evidence: %+v", payload)
	}
	newsIDs := make(map[string]struct{})
	for _, source := range payload.Sources {
		for _, newsID := range source.NewsIDs {
			newsIDs[newsID] = struct{}{}
		}
	}
	if len(newsIDs) == 0 {
		t.Fatalf("preflight News Feed Run produced no News IDs: %+v", payload)
	}
	stopCtx, stopCancel := context.WithTimeout(context.Background(), 15*time.Second)
	if err := component.Stop(stopCtx); err != nil {
		stopCancel()
		t.Fatalf("stop preflight News Feed Worker Runtime: %v", err)
	}
	stopCancel()
	stopped = true
	// Feed Observation 使用应用时钟，Run.SystemAsOf 使用数据库时钟。
	// 直接等待 MariaDB UTC 时钟越过所有预采集版本/观察时间，不能假设固定 sleep 足以覆盖时钟偏差。
	latestObservedAt := latestReportNewsObservationAt(t, ctx, db, newsIDs)
	waitForReportNewsDatabaseClock(t, ctx, db, latestObservedAt.Add(time.Second))
	systemAsOf := time.Now().UTC()
	seedReportResearchNewsAuthorizationSnapshots(
		t, ctx, db, reportProjectionCallerRef(owner.execution.moduleCapabilities), newsIDs, systemAsOf,
	)
	return newsIDs, latestObservedAt
}

func latestReportNewsObservationAt(
	t *testing.T,
	ctx context.Context,
	db *sql.DB,
	newsIDs map[string]struct{},
) time.Time {
	t.Helper()
	var latest time.Time
	for newsID := range newsIDs {
		var observedAt sql.NullTime
		err := db.QueryRowContext(ctx, `SELECT MAX(GREATEST(v.observed_at, o.observed_at))
			FROM news_item_versions v
			INNER JOIN news_observations o
				ON o.observation_id = v.observation_id AND o.news_id = v.news_id
			WHERE v.news_id = ?`, newsID).Scan(&observedAt)
		if err != nil {
			t.Fatalf("read preflight News PIT observation time for %s: %v", newsID, err)
		}
		if !observedAt.Valid {
			t.Fatalf("preflight News ID %s has no persisted PIT observation time", newsID)
		}
		if observedAt.Time.After(latest) {
			latest = observedAt.Time.UTC()
		}
	}
	if latest.IsZero() {
		t.Fatal("preflight News Evidence has no persisted PIT observation timestamp")
	}
	return latest
}

func waitForReportNewsDatabaseClock(
	t *testing.T,
	ctx context.Context,
	db *sql.DB,
	boundary time.Time,
) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		var databaseNow time.Time
		if err := db.QueryRowContext(ctx, "SELECT UTC_TIMESTAMP(6)").Scan(&databaseNow); err != nil {
			t.Fatalf("read MariaDB UTC clock before report Run: %v", err)
		}
		if databaseNow.UTC().After(boundary.UTC()) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("MariaDB UTC clock did not pass preflight News PIT boundary: database_now=%s boundary=%s",
				databaseNow.UTC(), boundary.UTC())
		}
		time.Sleep(100 * time.Millisecond)
	}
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
) {
	t.Helper()
	sourceID := fmt.Sprintf("report-l3-bbc-feed-%d", time.Now().UTC().UnixNano())
	// 使用真实 BBC RSS 源，保留 News Bootstrap 的真实 Feed Executor、采集、解析和入库链路。
	feedConfig := newsFeedStartupConfigAt(
		t, sourceID, "source-policy-v1", "", "operator-authorization:"+sourceID+":v1",
		"https://feeds.bbci.co.uk/news/rss.xml", "feeds.bbci.co.uk", "BBC News", "bbc.co.uk",
	)
	newsRepository, err := newsmodulebootstrap.NewRepository(db)
	if err != nil {
		t.Fatalf("create report L3 News Repository: %v", err)
	}
	owner, err := newResearchflowOwnerComposition(
		ctx, shared, newsRepository, feedConfig, capacity, 90*time.Second, dataModule,
	)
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
	reportTemplateFound := false
	for _, summary := range owner.execution.workflowSet.TemplateSummaries() {
		if summary.Ref == "report.research" && summary.Version == "3.0.0" &&
			summary.OutputKind == "complete_report" {
			reportTemplateFound = true
			break
		}
	}
	if !reportTemplateFound {
		t.Fatal("production WorkflowSet does not expose the current report.research template as complete_report")
	}

	// 先通过公开的 News Feed Researchflow 工作流完成真实采集，
	// 确保报告 Run 创建前已有可供 PIT 读取的 News Observation。
	preflightNewsIDs, preflightNewsObservedAt := precollectReportResearchNewsEvidence(t, ctx, owner, capacity, principalCtx, db)

	// 不替换模块 Executor：本 Run 直接执行 News Bootstrap 注册的生产 Feed Stage。
	parameters, err := os.ReadFile("../../../doc/researchflow/golden/quant-research-parameters-1.0.0.golden.json")
	if err != nil {
		t.Fatalf("read report L3 Quant parameters: %v", err)
	}
	var parameterDocument struct {
		Stages map[string]json.RawMessage `json:"stages"`
	}
	if err := json.Unmarshal(parameters, &parameterDocument); err != nil {
		t.Fatalf("decode report L3 Quant parameters: %v", err)
	}
	if parameterDocument.Stages == nil {
		t.Fatal("report L3 Quant parameter golden has no stages object")
	}
	parameterDocument.Stages[newsstage.CollectFeedsStageCode] = json.RawMessage(`{}`)
	parameters, err = json.Marshal(parameterDocument)
	if err != nil {
		t.Fatalf("encode report L3 parameters: %v", err)
	}
	created, err := owner.createRun.CreateRun(principalCtx, researchflowapplication.CreateRunCommand{
		SchemaVersion: "1.0.0", IdempotencyKey: fmt.Sprintf("report-research-l3-%d", time.Now().UTC().UnixNano()),
		TemplateRef: "report.research", TemplateVersion: "3.0.0",
		InputSnapshotRefs: []string{}, Parameters: parameters,
	})
	if err != nil {
		t.Fatalf("create report.research Run: %v", err)
	}
	if !created.Run.SystemAsOf.After(preflightNewsObservedAt) {
		t.Fatalf("preflight News Evidence is not visible at report Run SystemAsOf: latest_observed_at=%s run_system_as_of=%s",
			preflightNewsObservedAt, created.Run.SystemAsOf)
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
		if !researchflowdomain.StageStatus(stage.Status).Terminal() || stage.OutputRef == nil {
			t.Fatalf("report L3 Stage %s did not persist a terminal output: %+v", stage.StageCode, stage)
		}
	}

	stageOutputResources := newResearchflowStageOutputResourceReaderForTest(t, db)
	var feedStage *researchflowapplication.StageSnapshot
	for index := range loaded.Stages {
		if loaded.Stages[index].StageCode == newsstage.CollectFeedsStageCode {
			feedStage = &loaded.Stages[index]
			break
		}
	}
	if feedStage == nil || feedStage.OutputRef == nil {
		t.Fatal("report L3 Run has no persisted News Feed Stage output")
	}
	feedResource, err := stageOutputResources.GetStageOutputResource(ctx, *feedStage.OutputRef)
	if err != nil {
		t.Fatalf("read report L3 News Feed Stage output: %v", err)
	}
	var feedPayload newsstage.FeedCollectionOutput
	if err := json.Unmarshal(feedResource.Content, &feedPayload); err != nil {
		t.Fatalf("decode report L3 News Feed Stage output: %v", err)
	}
	if loaded.Run.Status != string(researchflowdomain.RunPartial) {
		t.Fatalf("report L3 Run status=%s, want partial because SMA20 is degraded under the current independent-stage policy; News Feed output=%+v; stages=%+v",
			loaded.Run.Status, feedPayload, loaded.Stages)
	}
	if feedPayload.SuccessSourceCount == 0 || feedPayload.CollectedEntryCount == 0 || feedPayload.IngestedCount == 0 {
		t.Fatalf("real News Feed Stage did not collect and ingest entries: %+v", feedPayload)
	}
	for _, source := range feedPayload.Sources {
		for _, newsID := range source.NewsIDs {
			if _, exists := preflightNewsIDs[newsID]; !exists {
				t.Fatalf("report L3 Feed produced NewsID %s without a pre-Run PIT observation", newsID)
			}
		}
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
	if record.RunRef != created.Run.RunRef || record.ResultRef == "" || record.SchemaVersion != "2.0.0" {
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
	if payload.SchemaVersion != "2.0.0" || payload.RunRef != created.Run.RunRef ||
		len(payload.Sources.QuantResultRefs) != 4 ||
		len(payload.Sources.EvidenceRefs) == 0 ||
		len(payload.Sources.ClaimRefs) != len(payload.Sources.EvidenceRefs) ||
		len(payload.Conclusion.NewsConclusionRefs) != len(payload.Sources.ClaimRefs) ||
		payload.RiskDecision.Status != "pass" || payload.ExplanationStatus != "unconfigured" {
		t.Fatalf("unexpected persisted report L3 content: %+v", payload)
	}
	if payload.Conclusion.DataStatus != "degraded" || payload.Conclusion.Actionability != "research_only" ||
		len(payload.Conclusion.DegradeReasons) == 0 {
		t.Fatalf("real News time/availability limits must be disclosed without blocking the report: %+v", payload.Conclusion)
	}
}

func seedReportResearchNewsAuthorizationSnapshots(
	t *testing.T,
	ctx context.Context,
	db *sql.DB,
	callerRef string,
	newsIDs map[string]struct{},
	systemAsOf time.Time,
) {
	t.Helper()
	repository, err := newsstorage.NewMySQLRepository(db)
	if err != nil {
		t.Fatalf("create News repository for report authorization fixtures: %v", err)
	}
	newsIDList := make([]string, 0, len(newsIDs))
	for newsID := range newsIDs {
		newsIDList = append(newsIDList, newsID)
	}
	sort.Strings(newsIDList)

	golden := loadNewsResearchGoldenBinding(t)
	for _, newsID := range newsIDList {
		pit, err := repository.GetEvidenceVersionAt(ctx, newsapp.GetEvidenceRequest{
			CallerRef: callerRef, PurposeCode: newsapp.EvidencePurposeResearchAnalysis,
			RequestedContentLevel: newsapp.EvidenceContentSummary, SystemAsOf: systemAsOf,
			NewsID: newsID, AvailabilityMode: newsapp.AvailabilityModeDegraded,
		})
		if err != nil {
			t.Fatalf("read precollected News PIT record for authorization fixture %s: %v", newsID, err)
		}
		resourceRef, err := newsdomain.NewsEvidenceResourceRef(pit.Version.NewsID, pit.Version.VersionNo)
		if err != nil {
			t.Fatalf("build News evidence resource ref for %s: %v", newsID, err)
		}

		binding := makeAllowedBinding(t, golden)
		binding.CallerRef = callerRef
		binding.ResourceRef = resourceRef
		binding.PurposeCode = reportProjectionPurpose
		binding.RequestedContentLevel = newsdomain.AuthorizationContentSummary
		binding.SourceRef = pit.Observation.SourceID
		binding.ProviderRef = newsdomain.NullableOpaqueRef{Present: true}
		if value := pit.Observation.ProviderOutputPolicyRef; value != "" {
			binding.ProviderRef.Value = &value
		}
		binding.EndpointRef = newsdomain.NullableOpaqueRef{Present: true}
		if value := pit.Observation.EndpointID; value != "" {
			binding.EndpointRef.Value = &value
		}

		snapshotRef := "policy-snapshot:news:report-l3:v1"
		binding.PolicySnapshot = newsdomain.AuthorizationPolicySnapshot{
			SnapshotRef: snapshotRef, SchemaVersion: "1.0.0",
			Policies: make([]newsdomain.AuthorizationPolicyVersion, 0, 3),
		}
		if binding.EndpointRef.Value != nil {
			binding.PolicySnapshot.Policies = append(binding.PolicySnapshot.Policies, newsdomain.AuthorizationPolicyVersion{
				PolicyType: newsdomain.NewsPolicyTypeEndpoint, PolicyRef: pit.Observation.EndpointID,
				PolicyVersion: pit.Observation.EndpointPolicyVersionID,
			})
		}
		if binding.ProviderRef.Value != nil {
			binding.PolicySnapshot.Policies = append(binding.PolicySnapshot.Policies, newsdomain.AuthorizationPolicyVersion{
				PolicyType: newsdomain.NewsPolicyTypeProviderOutput, PolicyRef: pit.Observation.ProviderOutputPolicyRef,
				PolicyVersion: pit.Observation.ProviderOutputPolicyVersionID,
			})
		}
		binding.PolicySnapshot.Policies = append(binding.PolicySnapshot.Policies, newsdomain.AuthorizationPolicyVersion{
			PolicyType: newsdomain.NewsPolicyTypeSource, PolicyRef: pit.Observation.SourceID,
			PolicyVersion: pit.Observation.SourcePolicyVersionID,
		})

		ref := &binding.AuthorizationRef
		ref.AuthorizationRef = "auth_report_" + newsID + "_v" + strconv.Itoa(pit.Version.VersionNo)
		ref.PolicyVersion = snapshotRef
		ref.Decision = newsdomain.AuthorizationDecisionAllowed
		ref.PurposeCode = reportProjectionPurpose
		ref.ContentLevel = newsdomain.AuthorizationContentSummary
		ref.SubjectRef = callerRef
		ref.ResourceRef = resourceRef
		ref.DecidedAt = time.Now().UTC().Add(-time.Second).Format(time.RFC3339Nano)
		expiresAt := time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339Nano)
		ref.ExpiresAt = newsdomain.NullableDateTime{Present: true, Value: &expiresAt}
		ref.Conditions = []string{}

		refJSON, err := json.Marshal(binding.AuthorizationRef)
		if err != nil {
			t.Fatalf("marshal News authorization ref for %s: %v", newsID, err)
		}
		snapshotJSON, err := json.Marshal(binding.PolicySnapshot)
		if err != nil {
			t.Fatalf("marshal News policy snapshot for %s: %v", newsID, err)
		}
		fingerprint, err := platformauth.Fingerprint(refJSON, snapshotJSON)
		if err != nil {
			t.Fatalf("fingerprint News authorization snapshot for %s: %v", newsID, err)
		}
		ref.DecisionFingerprint = fingerprint
		if err := newsdomain.ValidateNewsAuthorizationBindingForEvidence(binding, pit.Observation, pit.Version); err != nil {
			t.Fatalf("validate News authorization fixture for %s: %v", newsID, err)
		}
		if err := repository.AppendAuthorizationSnapshot(ctx, binding, pit.Observation, pit.Version); err != nil {
			t.Fatalf("persist News authorization snapshot for %s: %v", newsID, err)
		}
	}
}
