package contract

import "time"

// SearchCandidate 是 News 对外提供的搜索候选 DTO。
// 保留 Provider 身份和入库需要的原始字段，但不暴露 News Domain 类型。
type SearchCandidate struct {
	ProviderCode    string
	ProviderItemID  string
	SourceItemID    string
	PublisherName   string
	Author          string
	PublisherDomain string
	Title           string
	ProviderSummary string
	SubjectRefs     []string
	RawURL          string
	CanonicalURL    string
	PublishedAtRaw  string
	PublishedDate   string
	PublishedAt     *time.Time
	FetchedAt       *time.Time
	NormalizedAt    *time.Time
	ObservedAt      time.Time
	QueryDimension  string
	MissingFields   []string
}

// SearchProviderOutcome 保留每个搜索 Provider 的执行诊断。
type SearchProviderOutcome struct {
	ProviderCode   string
	QueryDimension string
	Status         string
	CandidateCount int
	ErrorCode      string
	Retryable      bool
	DurationNS     int64
	ObservedAt     time.Time
}

type SearchCandidateResult struct {
	Status      string
	FailureCode string
	Candidates  []SearchCandidate
	Outcomes    []SearchProviderOutcome
}

// FeedCandidate 是已正式入库 Feed 新闻在 Run 准入阶段所需的最小元数据。
type FeedCandidate struct {
	NewsID        string
	SourceRef     string
	PublishedAt   *time.Time
	PublishedDate string
	SubjectRefs   []string
	Title         string
	Summary       string
}

// SearchProviderIngestOutcome 保留逐 Provider 正式入库结果。
type SearchProviderIngestOutcome struct {
	ProviderCode   string
	Status         string
	Ingested       int
	Failed         int
	FailureCode    string
	FailureReasons map[string]int
}

// SearchCandidateIngestIdentity 保留本次写事务返回的准确身份绑定。
// VersionID 为空表示本次 Observation 没有创建新版本；调用方不得按 NewsID 或指纹反查。
type SearchCandidateIngestIdentity struct {
	NewsID        string
	ObservationID string
	VersionID     string
	VersionNo     int
}

type SearchCandidateIngestResult struct {
	Status           string
	NewsIDs          []string
	IngestIdentities []SearchCandidateIngestIdentity
	Ingested         int
	Failed           int
	FailureCode      string
	FailureReasons   map[string]int
	ProviderRuns     []SearchProviderIngestOutcome
}
