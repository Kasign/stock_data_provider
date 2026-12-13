package source

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"example.com/stock-analysis-flow/internal/news/app"
	"example.com/stock-analysis-flow/internal/news/domain"
	"example.com/stock-analysis-flow/internal/platform/fault"
	"example.com/stock-analysis-flow/internal/platform/httpclient"
)

// platformHTTPDoer binds one registered Source endpoint to one exact destination policy.
// The shared Platform Client lifecycle remains owned by the composition root.
type platformHTTPDoer struct {
	bound *httpclient.BoundDoer
}

// NewPlatformHTTPDoer creates one transport adapter for one Source/Endpoint registration.
// Source query parameters are retained because some feeds use them as part of their URL;
// userinfo and fragments remain forbidden.
func NewPlatformHTTPDoer(client *httpclient.Client, endpoint, dependency string, urlPolicy domain.SourceURLPolicy) (app.HTTPDoer, error) {
	if client == nil {
		return nil, app.ErrProviderConfig
	}
	policy, err := sourceDestinationPolicy(endpoint, dependency, urlPolicy)
	if err != nil {
		return nil, err
	}
	bound, err := client.Bind(policy)
	if err != nil {
		return nil, app.ErrProviderConfig
	}
	return &platformHTTPDoer{bound: bound}, nil
}

func sourceDestinationPolicy(endpoint, dependency string, urlPolicy domain.SourceURLPolicy) (httpclient.DestinationPolicy, error) {
	endpoint = strings.TrimSpace(endpoint)
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Opaque != "" || parsed.User != nil ||
		parsed.Hostname() == "" || parsed.Fragment != "" ||
		strings.HasSuffix(parsed.Host, ":") {
		return httpclient.DestinationPolicy{}, app.ErrProviderConfig
	}
	decision := domain.EvaluateSourceURL(endpoint, urlPolicy)
	if !decision.Allowed {
		return httpclient.DestinationPolicy{}, app.ErrProviderConfig
	}
	dependency = strings.TrimSpace(dependency)
	if !validSourceDependency(dependency) {
		return httpclient.DestinationPolicy{}, app.ErrProviderConfig
	}

	hosts := make([]string, 0, len(urlPolicy.AllowedHosts))
	for _, host := range urlPolicy.AllowedHosts {
		host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
		if host == "" {
			return httpclient.DestinationPolicy{}, app.ErrProviderConfig
		}
		found := false
		for _, existing := range hosts {
			if existing == host {
				found = true
				break
			}
		}
		if !found {
			hosts = append(hosts, host)
		}
	}
	ports := make([]uint16, 0, len(urlPolicy.AllowedPorts)+2)
	allowHTTP := false
	for _, scheme := range urlPolicy.AllowedSchemes {
		switch strings.ToLower(strings.TrimSpace(scheme)) {
		case "https":
			ports = appendUniquePort(ports, 443)
		case "http":
			allowHTTP = true
			ports = appendUniquePort(ports, 80)
		default:
			return httpclient.DestinationPolicy{}, app.ErrProviderConfig
		}
	}
	for _, port := range urlPolicy.AllowedPorts {
		if port == 0 {
			return httpclient.DestinationPolicy{}, app.ErrProviderConfig
		}
		ports = appendUniquePort(ports, port)
	}
	return httpclient.DestinationPolicy{
		Dependency:     dependency,
		AllowedHosts:   hosts,
		AllowedPorts:   ports,
		AllowHTTP:      allowHTTP,
		AllowRedirects: false,
		MaxRedirects:   0,
		Idempotent:     false,
	}, nil
}

func appendUniquePort(ports []uint16, port uint16) []uint16 {
	for _, existing := range ports {
		if existing == port {
			return ports
		}
	}
	return append(ports, port)
}

func validSourceDependency(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	for _, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') || char == '.' || char == '_' || char == '-' {
			continue
		}
		return false
	}
	return true
}

func (d *platformHTTPDoer) OpenStream(ctx context.Context, request *http.Request) (*app.SourceStreamResponse, error) {
	if d == nil || d.bound == nil || ctx == nil || request == nil || request.URL == nil {
		return nil, app.ErrProviderConfig
	}
	response, err := d.bound.OpenStream(ctx, request)
	if err != nil {
		return nil, sourceTransportErrorFromPlatform(err)
	}
	if response == nil {
		return nil, app.ErrProviderConfig
	}
	return &app.SourceStreamResponse{
		StatusCode: response.StatusCode,
		Header:     response.Header,
		Body:       response.Body,
	}, nil
}

func (d *platformHTTPDoer) Do(request *http.Request) (*http.Response, error) {
	if d == nil || d.bound == nil || request == nil || request.URL == nil {
		return nil, app.ErrProviderConfig
	}
	response, err := d.bound.Do(request)
	if err != nil {
		return nil, sourceTransportErrorFromPlatform(err)
	}
	return response, nil
}

type sourceTransportError struct {
	retryable bool
}

func (e *sourceTransportError) Error() string {
	return "news: source transport failed"
}

func (e *sourceTransportError) Retryable() bool {
	return e != nil && e.retryable
}

func sourceTransportErrorFromPlatform(err error) error {
	var platformFault *fault.Fault
	if errors.As(err, &platformFault) && platformFault != nil && platformFault.Validate() == nil {
		return &sourceTransportError{retryable: platformFault.Retryable}
	}
	return &sourceTransportError{}
}
