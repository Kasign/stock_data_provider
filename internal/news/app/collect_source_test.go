package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"example.com/stock-analysis-flow/internal/news/domain"
)

type sourceCatalogStub struct {
	registration SourceEndpointRegistration
	err          error
	afterLookup  func()
}

func (s sourceCatalogStub) LookupEndpoint(context.Context, string, string) (SourceEndpointRegistration, error) {
	if s.afterLookup != nil {
		s.afterLookup()
	}
	return s.registration, s.err
}

func (s sourceCatalogStub) ResolveCurrentSourceCollectionPolicies(
	_ context.Context, sourceRef, endpointRef string,
) (domain.SourcePolicy, string, *domain.EndpointPolicy, string, error) {
	if s.err != nil {
		return domain.SourcePolicy{}, "", nil, "", s.err
	}
	if sourceRef != s.registration.SourceID || endpointRef != s.registration.EndpointID {
		return domain.SourcePolicy{}, "", nil, "", ErrSourceCollectionPolicyUnavailable
	}
	endpointHash := ""
	if s.registration.EndpointPolicy != nil {
		endpointHash = testPolicyHash(*s.registration.EndpointPolicy)
	}
	return s.registration.SourcePolicy, testPolicyHash(s.registration.SourcePolicy), s.registration.EndpointPolicy, endpointHash, nil
}

type sourceCollectionPolicyResolverStub struct {
	source                 domain.SourcePolicy
	endpoint               *domain.EndpointPolicy
	sourceHash             string
	endpointHash           string
	err                    error
	sourceRef, endpointRef string
	calls                  int
}

func (s *sourceCollectionPolicyResolverStub) ResolveCurrentSourceCollectionPolicies(
	_ context.Context, sourceRef, endpointRef string,
) (domain.SourcePolicy, string, *domain.EndpointPolicy, string, error) {
	s.calls++
	s.sourceRef, s.endpointRef = sourceRef, endpointRef
	sourceHash := s.sourceHash
	if sourceHash == "" {
		sourceHash = testPolicyHash(s.source)
	}
	endpointHash := s.endpointHash
	if s.endpoint != nil && endpointHash == "" {
		endpointHash = testPolicyHash(*s.endpoint)
	}
	return s.source, sourceHash, s.endpoint, endpointHash, s.err
}

type sourceTransportStub struct {
	response   *http.Response
	err        error
	calls      int
	sourceID   string
	endpointID string
	afterDo    func()
}

func (s *sourceTransportStub) Do(_ context.Context, sourceID, endpointID string, request *http.Request) (*http.Response, error) {
	s.calls++
	s.sourceID, s.endpointID = sourceID, endpointID
	if s.afterDo != nil {
		s.afterDo()
	}
	if request.Method != http.MethodGet || request.URL.Host != "publisher.example" {
		return nil, errors.New("unexpected request")
	}
	return s.response, s.err
}

func approvedSourceRegistration() SourceEndpointRegistration {
	expires := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	return SourceEndpointRegistration{
		SourceID: "source-1", EndpointID: "rss-main", Enabled: true,
		URL: "https://publisher.example/feed.xml", PublisherName: "登记媒体",
		PublisherDomain: "publisher.example", AccessMethod: domain.AccessRSS,
		SourcePolicy: domain.SourcePolicy{
			Status:               domain.AuthorizationApproved,
			AllowedAccessMethods: []domain.AccessMethod{domain.AccessRSS},
			AllowedPurposes:      []domain.Purpose{domain.PurposeInternalPersonalResearch},
			AllowedContentKinds:  []domain.ContentKind{domain.ContentMetadata, domain.ContentFullText},
			AllowedStorageModes:  []domain.StorageMode{domain.StorageTransient},
			MaxRetention:         time.Minute, EffectiveAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			ExpiresAt: &expires, EvidenceRef: "license-source-1",
		},
		URLPolicy: domain.SourceURLPolicy{AllowedSchemes: []string{"https"}, AllowedHosts: []string{"publisher.example"}},
	}
}

func feedResponse(body string, contentType string, status int) *http.Response {
	return &http.Response{
		StatusCode: status, Header: http.Header{"Content-Type": []string{contentType}},
		Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)),
	}
}

func validCollectRequest() CollectSourceRequest {
	return CollectSourceRequest{
		SourceID: "source-1", EndpointID: "rss-main",
		Purpose: domain.PurposeInternalPersonalResearch, ContentKind: domain.ContentFullText,
		StorageMode: domain.StorageTransient, Retention: time.Second, MaxEntries: 10,
	}
}

func TestResolveRequestParamsBuildsShanghaiDateRangeAtExecutionTime(t *testing.T) {
	at := time.Date(2026, 12, 15, 6, 0, 0, 0, time.UTC) // 14:00 in Shanghai
	got, ok := resolveRequestParams(map[string]string{
		"pageSize": "30",
		"seDate":   "{{date_range:30}}",
		"column":   "sse",
	}, at)
	if !ok {
		t.Fatal("valid date-range token was rejected")
	}
	if got["seDate"] != "2026-11-15~2026-12-15" {
		t.Fatalf("date range=%q, want 2026-11-15~2026-12-15", got["seDate"])
	}
	if got["pageSize"] != "30" || got["column"] != "sse" {
		t.Fatalf("non-template parameters changed: %v", got)
	}
}

func TestResolveRequestParamsRejectsInvalidDateRangeToken(t *testing.T) {
	for _, token := range []string{"{{date_range:0}}", "{{date_range:366}}", "{{date_range:x}}", "{{date_range:30"} {
		if _, ok := resolveRequestParams(map[string]string{"seDate": token}, time.Now()); ok {
			t.Errorf("invalid token %q was accepted", token)
		}
	}
}

func TestCollectSourceFailsClosedWithoutCurrentPolicyResolver(t *testing.T) {
	transport := &sourceTransportStub{}
	useCase := NewCollectSource(sourceCatalogWithoutPolicyResolver{registration: approvedSourceRegistration()}, transport)
	_, err := useCase.Execute(context.Background(), validCollectRequest())
	if SourceCollectionErrorCode(err) != "source_current_policy_unavailable" || transport.calls != 0 {
		t.Fatalf("error=%v transport calls=%d, want fail-closed before network", err, transport.calls)
	}
}

type sourceCatalogWithoutPolicyResolver struct {
	registration SourceEndpointRegistration
}

func (s sourceCatalogWithoutPolicyResolver) LookupEndpoint(context.Context, string, string) (SourceEndpointRegistration, error) {
	return s.registration, nil
}

func TestCollectSourceUsesCurrentPolicyBeforeNetwork(t *testing.T) {
	registration := approvedSourceRegistration()
	// Catalog 中的策略故意保持旧快照；当前解析器返回的策略才是授权判断依据。
	registration.SourcePolicy.Status = domain.AuthorizationPending
	current := registration.SourcePolicy
	current.Status = domain.AuthorizationApproved
	resolver := &sourceCollectionPolicyResolverStub{source: current}
	transport := &sourceTransportStub{response: feedResponse(`<?xml version="1.0"?><rss version="2.0"><channel><title>媒体</title></channel></rss>`, "application/rss+xml", http.StatusOK)}
	useCase, err := NewCollectSourceWithPolicyResolver(
		sourceCatalogStub{registration: registration}, transport, resolver,
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := useCase.Execute(context.Background(), validCollectRequest()); err != nil {
		t.Fatal(err)
	}
	if resolver.calls != 1 || resolver.sourceRef != "source-1" || resolver.endpointRef != "rss-main" {
		t.Fatalf("resolver request mismatch: %+v", resolver)
	}
	if transport.calls != 1 {
		t.Fatalf("transport calls=%d, want 1", transport.calls)
	}
}

func TestCollectSourceFailsClosedWhenCurrentPolicyCannotBeResolved(t *testing.T) {
	registration := approvedSourceRegistration()
	resolver := &sourceCollectionPolicyResolverStub{err: ErrSourceCollectionPolicyUnavailable}
	transport := &sourceTransportStub{}
	useCase, err := NewCollectSourceWithPolicyResolver(
		sourceCatalogStub{registration: registration}, transport, resolver,
	)
	if err != nil {
		t.Fatal(err)
	}
	_, err = useCase.Execute(context.Background(), validCollectRequest())
	if SourceCollectionErrorCode(err) != "source_current_policy_unavailable" || transport.calls != 0 {
		t.Fatalf("error=%v transport calls=%d, want fail-closed before network", err, transport.calls)
	}
}

func TestNewCollectSourceWithPolicyResolverRequiresResolver(t *testing.T) {
	if _, err := NewCollectSourceWithPolicyResolver(sourceCatalogStub{}, &sourceTransportStub{}, nil); !errors.Is(err, ErrSourceCollectionPolicyUnavailable) {
		t.Fatalf("constructor error=%v, want resolver required", err)
	}
}

func TestCollectSourceFeedSuccessUsesRegisteredEndpointAndPolicy(t *testing.T) {
	body := `<?xml version="1.0"?><rss version="2.0"><channel><title>媒体 Feed</title><item><guid>item-1</guid><title>新闻标题</title><link>https://publisher.example/story/1</link><description>来源摘要</description><pubDate>Wed, 04 Nov 2026 10:30:00 +0800</pubDate></item></channel></rss>`
	transport := &sourceTransportStub{response: feedResponse(body, "application/rss+xml; charset=utf-8", http.StatusOK)}
	useCase := NewCollectSource(sourceCatalogStub{registration: approvedSourceRegistration()}, transport)
	useCase.now = func() time.Time { return time.Date(2026, 11, 5, 10, 0, 0, 0, time.UTC) }

	result, err := useCase.Execute(context.Background(), validCollectRequest())
	if err != nil {
		t.Fatal(err)
	}
	if transport.calls != 1 || transport.sourceID != "source-1" || transport.endpointID != "rss-main" {
		t.Fatalf("transport selection=%+v", transport)
	}
	if result.CollectionPurpose != validCollectRequest().Purpose ||
		result.SourcePolicyHash != testPolicyHash(approvedSourceRegistration().SourcePolicy) || result.EndpointPolicyHash != "" ||
		!result.PolicyEvaluatedAt.Equal(time.Date(2026, 11, 5, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("policy trace=%+v", result)
	}
	trace := result.ObservationPolicyTrace()
	if trace.EndpointID != "" || trace.EndpointPolicyHash != "" {
		t.Fatalf("unversioned endpoint must not become an authorization policy reference: %+v", trace)
	}
	if result.FeedFormat != "rss" || result.FeedTitle != "媒体 Feed" || len(result.Entries) != 1 {
		t.Fatalf("result=%+v", result)
	}
	item := result.Entries[0]
	if item.Candidate.SourceItemID != "item-1" || item.Candidate.PublisherName != "登记媒体" ||
		item.Candidate.CanonicalURL != "https://publisher.example/story/1" ||
		item.Content.SourceSummary != "来源摘要" {
		t.Fatalf("collected entry=%+v", item)
	}
}

func TestCollectSourceDoesNotReturnContentAboveRequestedMetadata(t *testing.T) {
	body := `<?xml version="1.0"?><rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/"><channel><title>媒体 Feed</title><item><guid>item-1</guid><title>新闻标题</title><link>https://publisher.example/story/1</link><description>来源摘要</description><content:encoded><![CDATA[正文内容不应返回]]></content:encoded><enclosure url="https://publisher.example/file.pdf" type="application/pdf" length="10"/></item></channel></rss>`
	transport := &sourceTransportStub{response: feedResponse(body, "application/rss+xml", http.StatusOK)}
	useCase := NewCollectSource(sourceCatalogStub{registration: approvedSourceRegistration()}, transport)
	request := validCollectRequest()
	request.ContentKind = domain.ContentMetadata

	result, err := useCase.Execute(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Entries) != 1 {
		t.Fatalf("entries=%+v", result.Entries)
	}
	content := result.Entries[0].Content
	if content.SourceSummary != "" || content.Body != nil ||
		content.BodyDeclaredTypeRaw != "" || content.ExternalBodyReference != "" ||
		len(content.Attachments) != 0 {
		t.Fatalf("metadata-only request returned higher-level payload: %+v", content)
	}
}

func TestCollectSourceRejectsUnauthorizedSourceBeforeNetwork(t *testing.T) {
	registration := approvedSourceRegistration()
	registration.SourcePolicy.Status = domain.AuthorizationPending
	transport := &sourceTransportStub{}
	useCase := NewCollectSource(sourceCatalogStub{registration: registration}, transport)

	_, err := useCase.Execute(context.Background(), validCollectRequest())
	if SourceCollectionErrorCode(err) != "news.policy.source_pending" || transport.calls != 0 {
		t.Fatalf("error=%v calls=%d", err, transport.calls)
	}
}

func TestCollectSourceRejectsUnregisteredHostBeforeNetwork(t *testing.T) {
	registration := approvedSourceRegistration()
	registration.URL = "https://other.example/feed.xml"
	transport := &sourceTransportStub{}
	useCase := NewCollectSource(sourceCatalogStub{registration: registration}, transport)

	_, err := useCase.Execute(context.Background(), validCollectRequest())
	if SourceCollectionErrorCode(err) != "news.source_url.host_not_allowed" || transport.calls != 0 {
		t.Fatalf("error=%v calls=%d", err, transport.calls)
	}
}

func TestCollectSourceRejectsOversizedBody(t *testing.T) {
	registration := approvedSourceRegistration()
	registration.MaxResponseBytes = 8
	transport := &sourceTransportStub{response: feedResponse("<rss>too large</rss>", "application/rss+xml", http.StatusOK)}
	useCase := NewCollectSource(sourceCatalogStub{registration: registration}, transport)

	_, err := useCase.Execute(context.Background(), validCollectRequest())
	if SourceCollectionErrorCode(err) != "source_response_too_large" {
		t.Fatalf("error=%v", err)
	}
}

func TestCollectSourceRejectsContentTypeAndFormatMismatch(t *testing.T) {
	body := `<?xml version="1.0"?><rss version="2.0"><channel/></rss>`
	for _, testCase := range []struct {
		contentType string
		code        string
	}{
		{"text/html", "source_content_type_unsupported"},
		{"application/atom+xml", "source_feed_format_mismatch"},
	} {
		transport := &sourceTransportStub{response: feedResponse(body, testCase.contentType, http.StatusOK)}
		useCase := NewCollectSource(sourceCatalogStub{registration: approvedSourceRegistration()}, transport)
		_, err := useCase.Execute(context.Background(), validCollectRequest())
		if SourceCollectionErrorCode(err) != testCase.code {
			t.Errorf("content type %q: error=%v", testCase.contentType, err)
		}
	}
}

func TestCollectSourceAcceptsGenericXMLContentTypeAndValidatesFeedRoot(t *testing.T) {
	testCases := []struct {
		name        string
		contentType string
		body        string
		wantFormat  string
	}{
		{
			name:        "RSS served as text/xml",
			contentType: "text/xml; charset=utf-8",
			body:        `<?xml version="1.0"?><rss version="2.0"><channel><title>RSS</title></channel></rss>`,
			wantFormat:  "rss",
		},
		{
			name:        "Atom served as application/xml",
			contentType: "application/xml",
			body:        `<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom"><title>Atom</title></feed>`,
			wantFormat:  "atom",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			transport := &sourceTransportStub{response: feedResponse(testCase.body, testCase.contentType, http.StatusOK)}
			useCase := NewCollectSource(sourceCatalogStub{registration: approvedSourceRegistration()}, transport)
			result, err := useCase.Execute(context.Background(), validCollectRequest())
			if err != nil {
				t.Fatal(err)
			}
			if string(result.FeedFormat) != testCase.wantFormat {
				t.Fatalf("feed format=%q, want %q", result.FeedFormat, testCase.wantFormat)
			}
		})
	}
}

func TestCollectSourceMapsHTTPStatusWithoutLeakingBody(t *testing.T) {
	transport := &sourceTransportStub{response: feedResponse("sensitive upstream body", "application/rss+xml", http.StatusTooManyRequests)}
	useCase := NewCollectSource(sourceCatalogStub{registration: approvedSourceRegistration()}, transport)

	_, err := useCase.Execute(context.Background(), validCollectRequest())
	var collectionErr *SourceCollectionError
	if !errors.As(err, &collectionErr) || collectionErr.Code != "source_http_status_429" || !collectionErr.Retryable {
		t.Fatalf("error=%v", err)
	}
	if strings.Contains(err.Error(), "sensitive") {
		t.Fatalf("error leaked response body: %v", err)
	}
}

func TestCollectSourceRequiresTransientRequestOnlyPolicy(t *testing.T) {
	transport := &sourceTransportStub{}
	useCase := NewCollectSource(sourceCatalogStub{registration: approvedSourceRegistration()}, transport)
	request := validCollectRequest()
	request.StorageMode = domain.StoragePersistentFullText

	_, err := useCase.Execute(context.Background(), request)
	if !errors.Is(err, ErrSourceCollectionRequest) || transport.calls != 0 {
		t.Fatalf("error=%v calls=%d", err, transport.calls)
	}
}

func TestCollectSourceSkipsCatalogFailure(t *testing.T) {
	transport := &sourceTransportStub{}
	useCase := NewCollectSource(sourceCatalogStub{err: ErrSourceEndpointNotFound}, transport)

	_, err := useCase.Execute(context.Background(), validCollectRequest())
	var collectionErr *SourceCollectionError
	if !errors.As(err, &collectionErr) || !collectionErr.Skipped || transport.calls != 0 {
		t.Fatalf("error=%v calls=%d", err, transport.calls)
	}
}

func TestCollectSourceUnknownTransportErrorIsNotRetryable(t *testing.T) {
	for _, testCase := range []struct {
		err       error
		retryable bool
	}{
		{errors.New("connection refused"), false},
		{context.DeadlineExceeded, true},
	} {
		transport := &sourceTransportStub{err: testCase.err}
		useCase := NewCollectSource(sourceCatalogStub{registration: approvedSourceRegistration()}, transport)
		_, err := useCase.Execute(context.Background(), validCollectRequest())
		var collectionErr *SourceCollectionError
		if !errors.As(err, &collectionErr) || collectionErr.Retryable != testCase.retryable {
			t.Errorf("transport error %v: result=%+v", testCase.err, collectionErr)
		}
	}
}

func TestCollectSourceRequiresCurrentPolicyHashes(t *testing.T) {
	endpointPolicy := &domain.EndpointPolicy{Status: domain.AuthorizationApproved, EvidenceRef: "endpoint-license-1"}
	testCases := []struct {
		name     string
		resolver *sourceCollectionPolicyResolverStub
	}{
		{
			name:     "invalid source policy hash",
			resolver: &sourceCollectionPolicyResolverStub{source: approvedSourceRegistration().SourcePolicy, sourceHash: "not-a-hash"},
		},
		{
			name: "endpoint policy without hash",
			resolver: &sourceCollectionPolicyResolverStub{
				source: approvedSourceRegistration().SourcePolicy, endpoint: endpointPolicy, endpointHash: "not-a-hash",
			},
		},
		{
			name: "registration endpoint policy missing from current resolver",
			resolver: &sourceCollectionPolicyResolverStub{
				source: approvedSourceRegistration().SourcePolicy,
			},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			registration := approvedSourceRegistration()
			if testCase.name != "invalid source policy hash" {
				registration.EndpointPolicy = endpointPolicy
			}
			transport := &sourceTransportStub{}
			useCase, err := NewCollectSourceWithPolicyResolver(
				sourceCatalogStub{registration: registration}, transport, testCase.resolver,
			)
			if err != nil {
				t.Fatal(err)
			}

			_, err = useCase.Execute(context.Background(), validCollectRequest())
			if SourceCollectionErrorCode(err) != "source_current_policy_unavailable" || transport.calls != 0 {
				t.Fatalf("error=%v calls=%d", err, transport.calls)
			}
		})
	}
}

func TestCollectSourceReturnsEndpointPolicyHashWhenApplied(t *testing.T) {
	registration := approvedSourceRegistration()
	registration.EndpointPolicy = &domain.EndpointPolicy{
		Status:      domain.AuthorizationApproved,
		EvidenceRef: "endpoint-license-1",
	}
	body := "<?xml version=\"1.0\"?><rss version=\"2.0\"><channel><title>媒体 Feed</title></channel></rss>"
	transport := &sourceTransportStub{
		response: feedResponse(body, "application/rss+xml", http.StatusOK),
	}
	useCase := NewCollectSource(sourceCatalogStub{registration: registration}, transport)

	result, err := useCase.Execute(context.Background(), validCollectRequest())
	if err != nil {
		t.Fatal(err)
	}
	if result.SourcePolicyHash != testPolicyHash(registration.SourcePolicy) ||
		result.EndpointPolicyHash != testPolicyHash(*registration.EndpointPolicy) {
		t.Fatalf("policy trace=%+v", result)
	}
}

type sourceRetryableTestError struct {
	retryable bool
}

func (e sourceRetryableTestError) Error() string   { return "classified source transport error" }
func (e sourceRetryableTestError) Retryable() bool { return e.retryable }

func TestSourceTransportRetryableUsesAdapterClassification(t *testing.T) {
	if !sourceTransportRetryable(sourceRetryableTestError{retryable: true}) {
		t.Fatal("classified retryable transport error was not recognized")
	}
	if sourceTransportRetryable(sourceRetryableTestError{retryable: false}) {
		t.Fatal("classified non-retryable transport error was marked retryable")
	}
	if sourceTransportRetryable(errors.New("unknown transport error")) {
		t.Fatal("unknown transport error must remain non-retryable")
	}
}

func TestCollectSourceRecordsFetchAndNormalizationTimesSeparately(t *testing.T) {
	body := `<?xml version="1.0"?><rss version="2.0"><channel><item><guid>item-1</guid><title>标题</title><link>https://publisher.example/item-1</link></item></channel></rss>`
	transport := &sourceTransportStub{response: feedResponse(body, "application/rss+xml", http.StatusOK)}
	useCase := NewCollectSource(sourceCatalogStub{registration: approvedSourceRegistration()}, transport)
	policyAt := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	fetchedAt := policyAt.Add(time.Second)
	normalizedAt := policyAt.Add(2 * time.Second)
	times := []time.Time{policyAt, fetchedAt, normalizedAt}
	index := 0
	useCase.now = func() time.Time {
		value := times[index]
		index++
		return value
	}

	result, err := useCase.Execute(context.Background(), validCollectRequest())
	if err != nil {
		t.Fatal(err)
	}
	if index != len(times) {
		t.Fatalf("clock calls=%d, want %d", index, len(times))
	}
	if !result.FetchedAt.Equal(fetchedAt) || !result.NormalizedAt.Equal(normalizedAt) ||
		!result.ObservedAt.Equal(normalizedAt) {
		t.Fatalf("collection timestamps=%+v", result)
	}
	if len(result.Entries) != 1 {
		t.Fatalf("entries=%d, want 1", len(result.Entries))
	}
	candidate := result.Entries[0].Candidate
	if candidate.FetchedAt == nil || !candidate.FetchedAt.Equal(fetchedAt) ||
		candidate.NormalizedAt == nil || !candidate.NormalizedAt.Equal(normalizedAt) ||
		!candidate.ObservedAt.Equal(normalizedAt) {
		t.Fatalf("candidate timestamps=%+v", candidate)
	}
}

func TestCollectSourceStopsAfterContextCancellationAtDependencyBoundaries(t *testing.T) {
	for _, boundary := range []string{"source catalog", "source transport"} {
		t.Run(boundary, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			catalog := sourceCatalogStub{registration: approvedSourceRegistration()}
			transport := &sourceTransportStub{response: feedResponse("<rss/>", "application/rss+xml", http.StatusOK)}
			if boundary == "source catalog" {
				catalog.afterLookup = cancel
			} else {
				transport.afterDo = cancel
			}
			useCase := NewCollectSource(catalog, transport)
			_, err := useCase.Execute(ctx, validCollectRequest())
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("Execute() error=%v, want context.Canceled", err)
			}
			if boundary == "source catalog" && transport.calls != 0 {
				t.Fatalf("transport called after catalog cancellation: %d", transport.calls)
			}
		})
	}
}

func TestCollectSourceStopsAfterCancellationDuringNormalization(t *testing.T) {
	body := `<?xml version="1.0"?><rss version="2.0"><channel><item><guid>item-1</guid><title>标题</title><link>https://publisher.example/item-1</link></item></channel></rss>`
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	transport := &sourceTransportStub{response: feedResponse(body, "application/rss+xml", http.StatusOK)}
	useCase := NewCollectSource(sourceCatalogStub{registration: approvedSourceRegistration()}, transport)
	clockCalls := 0
	useCase.now = func() time.Time {
		clockCalls++
		if clockCalls == 3 {
			cancel()
		}
		return time.Date(2026, 11, 10, 10, 0, 0, 0, time.UTC).Add(time.Duration(clockCalls) * time.Second)
	}
	if _, err := useCase.Execute(ctx, validCollectRequest()); !errors.Is(err, context.Canceled) {
		t.Fatalf("Execute() error=%v, want context.Canceled", err)
	}
	if clockCalls != 3 {
		t.Fatalf("clock calls=%d, want cancellation at normalization boundary", clockCalls)
	}
}

type cninfoPDFTransportStub struct {
	calls     int
	responses []*http.Response
	hosts     []string
}

func (s *cninfoPDFTransportStub) Do(_ context.Context, sourceID, endpointID string, request *http.Request) (*http.Response, error) {
	if sourceID != "cninfo" || endpointID != "announcements" || s.calls >= len(s.responses) {
		return nil, errors.New("unexpected CNINFO transport request")
	}
	wantHost := "www.cninfo.com.cn"
	wantMethod := http.MethodPost
	if s.calls == 1 {
		wantHost = "static.cninfo.com.cn"
		wantMethod = http.MethodGet
	}
	if request.URL.Host != wantHost || request.Method != wantMethod {
		return nil, errors.New("unexpected CNINFO request destination")
	}
	if s.calls == 0 && (request.Header.Get("Origin") != "https://www.cninfo.com.cn" ||
		request.Header.Get("X-Requested-With") != "XMLHttpRequest" ||
		request.Header.Get("Referer") == "") {
		return nil, errors.New("CNINFO API browser headers are missing")
	}
	if s.calls == 1 && request.Header.Get("Referer") != "https://www.cninfo.com.cn/" {
		return nil, errors.New("CNINFO PDF referer is missing")
	}
	s.hosts = append(s.hosts, request.URL.Host)
	response := s.responses[s.calls]
	s.calls++
	return response, nil
}

func cninfoPDFRegistration(includeStaticHost bool) SourceEndpointRegistration {
	hosts := []string{"www.cninfo.com.cn"}
	if includeStaticHost {
		hosts = append(hosts, "static.cninfo.com.cn")
	}
	expires := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	return SourceEndpointRegistration{
		SourceID: "cninfo", EndpointID: "announcements", Enabled: true,
		URL:           "https://www.cninfo.com.cn/new/hisAnnouncement/query",
		PublisherName: "巨潮资讯网", PublisherDomain: "cninfo.com.cn",
		AccessMethod: domain.AccessOfficialAPI,
		SourcePolicy: domain.SourcePolicy{
			Status:               domain.AuthorizationApproved,
			AllowedAccessMethods: []domain.AccessMethod{domain.AccessOfficialAPI},
			AllowedPurposes:      []domain.Purpose{domain.PurposeInternalPersonalResearch},
			AllowedContentKinds:  []domain.ContentKind{domain.ContentAbstract},
			AllowedStorageModes:  []domain.StorageMode{domain.StorageTransient},
			MaxRetention:         time.Hour,
			EffectiveAt:          time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			ExpiresAt:            &expires, EvidenceRef: "personal-use:cninfo",
		},
		URLPolicy: domain.SourceURLPolicy{
			AllowedSchemes: []string{"https"}, AllowedHosts: hosts, AllowedPorts: []uint16{443},
		},
		MaxResponseBytes: 1 << 20,
		RequestParams:    map[string]string{"stock": "600036,gssh0600036", "seDate": "2026-10-01~2026-11-27"},
	}
}

func cninfoAPIResponse() *http.Response {
	body := `{"announcements":[{"announcementId":"1225649239","announcementTitle":"招商银行股份有限公司2026年第三季度报告","announcementTime":1793376000000,"adjunctUrl":"finalpage/2026-10-31/1225649239.PDF","orgId":"gssh0600036"}]}`
	return feedResponse(body, "application/json", http.StatusOK)
}

func cninfoPDFResponse() *http.Response {
	body := "%PDF-1.4\n%fixture"
	return feedResponse(body, "application/pdf", http.StatusOK)
}

func TestCollectSourceExtractsCNINFOPDFOnlyThroughRegisteredStaticHost(t *testing.T) {
	transport := &cninfoPDFTransportStub{responses: []*http.Response{cninfoAPIResponse(), cninfoPDFResponse()}}
	registration := cninfoPDFRegistration(true)
	useCase := NewCollectSource(sourceCatalogStub{registration: registration}, transport)
	useCase.pdfTextExtractor = func(_ context.Context, payload []byte) (string, error) {
		if !strings.HasPrefix(string(payload), "%PDF-") {
			t.Fatalf("extractor payload is not a PDF: %q", payload)
		}
		return "招商银行2026年第三季度报告\n营业收入同比增长，归属于股东的净利润有所变化。", nil
	}
	request := CollectSourceRequest{
		SourceID: "cninfo", EndpointID: "announcements",
		Purpose: domain.PurposeInternalPersonalResearch, ContentKind: domain.ContentAbstract,
		StorageMode: domain.StorageTransient, Retention: time.Minute, MaxEntries: 10,
	}
	result, err := useCase.Execute(context.Background(), request)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if transport.calls != 2 || len(transport.hosts) != 2 ||
		transport.hosts[0] != "www.cninfo.com.cn" || transport.hosts[1] != "static.cninfo.com.cn" {
		t.Fatalf("transport calls=%d hosts=%v, want API then static PDF host", transport.calls, transport.hosts)
	}
	if len(result.Entries) != 1 {
		t.Fatalf("entries=%d, want 1", len(result.Entries))
	}
	entry := result.Entries[0]
	if entry.Candidate.CanonicalURL != "https://static.cninfo.com.cn/finalpage/2026-10-31/1225649239.PDF" {
		t.Fatalf("canonical PDF URL = %q", entry.Candidate.CanonicalURL)
	}
	if entry.Content.SourceSummaryOrigin != domain.ContentOriginPDFTextExcerpt ||
		!strings.Contains(entry.Content.SourceSummary, "营业收入同比增长") {
		t.Fatalf("PDF excerpt was not attached to the authorized summary layer: %+v", entry.Content)
	}
}

func TestCollectSourceDoesNotFetchCNINFOPDFOutsideAllowlist(t *testing.T) {
	transport := &cninfoPDFTransportStub{responses: []*http.Response{cninfoAPIResponse()}}
	registration := cninfoPDFRegistration(false)
	useCase := NewCollectSource(sourceCatalogStub{registration: registration}, transport)
	request := CollectSourceRequest{
		SourceID: "cninfo", EndpointID: "announcements",
		Purpose: domain.PurposeInternalPersonalResearch, ContentKind: domain.ContentAbstract,
		StorageMode: domain.StorageTransient, Retention: time.Minute, MaxEntries: 10,
	}
	result, err := useCase.Execute(context.Background(), request)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if transport.calls != 1 {
		t.Fatalf("transport calls=%d, want API only; disallowed attachment host must not be contacted", transport.calls)
	}
	if len(result.Entries) != 1 || result.Entries[0].Content.SourceSummary != "" {
		t.Fatalf("disallowed PDF content was returned: %+v", result.Entries)
	}
	foundIssue := false
	for _, field := range result.Entries[0].Candidate.MissingFields {
		if field == "pdf_attachment_url_not_allowed" {
			foundIssue = true
		}
	}
	if !foundIssue {
		t.Fatalf("missing-field diagnostics do not identify the rejected attachment URL: %v", result.Entries[0].Candidate.MissingFields)
	}
}

func TestCollectSourcePreservesDateOnlyPublication(t *testing.T) {
	body := `<?xml version="1.0"?><rss version="2.0"><channel><title>媒体 Feed</title><item><guid>item-date-only</guid><title>日期级新闻</title><link>https://publisher.example/story/date-only</link><description>来源摘要</description><pubDate>2026-11-04</pubDate></item></channel></rss>`
	transport := &sourceTransportStub{response: feedResponse(body, "application/rss+xml", http.StatusOK)}
	useCase := NewCollectSource(sourceCatalogStub{registration: approvedSourceRegistration()}, transport)

	result, err := useCase.Execute(context.Background(), validCollectRequest())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Entries) != 1 {
		t.Fatalf("collected entries=%+v", result.Entries)
	}

	// 日期级发布时间必须从 Feed 原文贯通到 Candidate，不能补造具体时分秒。
	candidate := result.Entries[0].Candidate
	if candidate.PublishedAtRaw != "2026-11-04" || candidate.PublishedAt != nil ||
		candidate.PublishedDate != "2026-11-04" || len(candidate.MissingFields) != 0 {
		t.Fatalf("日期级发布时间没有正确保留: %+v", candidate)
	}
}
