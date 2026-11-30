package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	marketdatabootstrap "example.com/stock-analysis-flow/internal/marketdata/bootstrap"
	marketdataprovider "example.com/stock-analysis-flow/internal/marketdata/provider"
	marketdatatransport "example.com/stock-analysis-flow/internal/marketdata/transport"
	platformhttpclient "example.com/stock-analysis-flow/internal/platform/httpclient"
	"example.com/stock-analysis-flow/internal/server/resources"
)

func newMarketDataDependencies(shared *resources.Resources) (marketdatabootstrap.Dependencies, error) {
	if shared == nil || shared.HTTPClient == nil { return marketdatabootstrap.Dependencies{}, errors.New("Root Platform HTTP Client is required by Market Data") }
	return marketdatabootstrap.Dependencies{
		RequireEgressDependencies: true,
		BindHTTPDestination: func(raw, dependency string) (marketdataprovider.HTTPDoer, error) {
			u, err := url.Parse(strings.TrimSpace(raw))
			if err != nil || u == nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") { return nil, fmt.Errorf("invalid Market Data endpoint for %s", dependency) }
			port := uint16(443); if u.Scheme == "http" { port = 80 }
			if explicit := u.Port(); explicit != "" { parsed, parseErr := strconv.ParseUint(explicit, 10, 16); if parseErr != nil || parsed == 0 { return nil, fmt.Errorf("invalid Market Data endpoint port for %s", dependency) }; port = uint16(parsed) }
			return shared.BindHTTPDestination(platformhttpclient.DestinationPolicy{Dependency: dependency, AllowedHosts: []string{strings.ToLower(u.Hostname())}, AllowedPorts: []uint16{port}, AllowHTTP: u.Scheme == "http", AllowRedirects: false, Idempotent: true})
		},
		BindTCPDestinations: newMarketDataTCPDialer,
	}, nil
}

func newMarketDataTCPDialer(configured []string) (marketdatatransport.DialContextFunc, error) {
	allowed := make(map[string]struct{}, len(configured))
	for _, raw := range configured { address, err := normalizeMarketDataTCPAddress(raw); if err != nil { return nil, err }; allowed[address] = struct{}{} }
	if len(allowed) == 0 { return nil, errors.New("at least one configured TCP endpoint is required") }
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		if network != "tcp" && network != "tcp4" && network != "tcp6" { return nil, errors.New("Market Data TCP egress only permits TCP") }
		canonical, err := normalizeMarketDataTCPAddress(address); if err != nil { return nil, err }
		if _, ok := allowed[canonical]; !ok { return nil, fmt.Errorf("Market Data TCP destination %q is not allowlisted", canonical) }
		host, port, _ := net.SplitHostPort(canonical); ips, err := resolvePublicMarketDataIPs(ctx, host); if err != nil { return nil, err }
		dialer := &net.Dialer{Timeout: 5*time.Second, KeepAlive: 30*time.Second}; var lastErr error
		for _, ip := range ips { conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port)); if dialErr == nil { return conn, nil }; lastErr = dialErr }
		if lastErr == nil { lastErr = errors.New("no public IP address resolved for Market Data TCP destination") }; return nil, lastErr
	}, nil
}
func normalizeMarketDataTCPAddress(raw string) (string, error) {
	raw = strings.TrimSpace(raw); if raw == "" { return "", errors.New("Market Data TCP destination is empty") }
	host, port, err := net.SplitHostPort(raw); if err != nil { host = strings.Trim(strings.TrimSpace(raw), "[]"); port = "7709"; if host == "" { return "", errors.New("Market Data TCP destination host is empty") } }
	parsed, err := strconv.ParseUint(port, 10, 16); if err != nil || parsed == 0 { return "", errors.New("Market Data TCP destination port is invalid") }
	return net.JoinHostPort(strings.ToLower(host), strconv.FormatUint(parsed, 10)), nil
}
func resolvePublicMarketDataIPs(ctx context.Context, host string) ([]netip.Addr, error) {
	if literal, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil { literal = literal.Unmap(); if !isPublicMarketDataIP(literal) { return nil, errors.New("Market Data TCP destination resolved to a non-public IP") }; return []netip.Addr{literal}, nil }
	resolved, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host); if err != nil { return nil, fmt.Errorf("resolve Market Data TCP destination: %w", err) }; if len(resolved) == 0 { return nil, errors.New("Market Data TCP destination resolved to no IP addresses") }
	ips := make([]netip.Addr, 0, len(resolved)); for _, ip := range resolved { ip = ip.Unmap(); if !isPublicMarketDataIP(ip) { return nil, errors.New("Market Data TCP destination resolved to a non-public IP") }; ips = append(ips, ip) }; return ips, nil
}
func isPublicMarketDataIP(ip netip.Addr) bool {
	if !ip.IsValid() || ip.Is4In6() || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() { return false }
	blocked := []netip.Prefix{netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("fc00::/7"), netip.MustParsePrefix("fe80::/10"), netip.MustParsePrefix("ff00::/8")}
	for _, prefix := range blocked { if prefix.Contains(ip) { return false } }; return true
}
