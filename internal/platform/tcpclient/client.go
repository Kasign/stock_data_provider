// Package tcpclient provides policy-bound TCP egress for Platform consumers.
package tcpclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

const (
	defaultDialTimeout = 5 * time.Second
	defaultKeepAlive   = 30 * time.Second
)

type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

type Dialer interface {
	DialContext(ctx context.Context, network, address string) (net.Conn, error)
}

type Config struct {
	Resolver    Resolver
	Dialer      Dialer
	DialTimeout time.Duration
}

type DestinationPolicy struct {
	Dependency       string
	AllowedAddresses []string
}

type Client struct {
	resolver Resolver
	dialer   Dialer
	timeout  time.Duration
}

type DialContextFunc func(ctx context.Context, network, address string) (net.Conn, error)

type BoundDialer struct {
	client  *Client
	allowed map[string]struct{}
}

func New(cfg Config) (*Client, error) {
	if cfg.DialTimeout <= 0 {
		cfg.DialTimeout = defaultDialTimeout
	}
	if cfg.Resolver == nil {
		cfg.Resolver = net.DefaultResolver
	}
	if cfg.Dialer == nil {
		cfg.Dialer = &net.Dialer{Timeout: cfg.DialTimeout, KeepAlive: defaultKeepAlive}
	}
	return &Client{
		resolver: cfg.Resolver,
		dialer:   cfg.Dialer,
		timeout:  cfg.DialTimeout,
	}, nil
}

func (c *Client) Bind(policy DestinationPolicy) (*BoundDialer, error) {
	if c == nil || policy.Dependency == "" || len(policy.Dependency) > 128 {
		return nil, errors.New("invalid TCP destination dependency")
	}
	if len(policy.AllowedAddresses) == 0 || len(policy.AllowedAddresses) > 64 {
		return nil, errors.New("TCP destination allowlist must contain 1 to 64 addresses")
	}
	allowed := make(map[string]struct{}, len(policy.AllowedAddresses))
	for _, raw := range policy.AllowedAddresses {
		address, err := normalizeAddress(raw)
		if err != nil {
			return nil, fmt.Errorf("invalid TCP destination allowlist entry: %w", err)
		}
		allowed[address] = struct{}{}
	}
	return &BoundDialer{client: c, allowed: allowed}, nil
}

func (b *BoundDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	if b == nil || b.client == nil || ctx == nil {
		return nil, errors.New("TCP egress is not configured")
	}
	if network != "tcp" && network != "tcp4" && network != "tcp6" {
		return nil, errors.New("TCP egress only permits TCP networks")
	}
	canonical, err := normalizeAddress(address)
	if err != nil {
		return nil, err
	}
	if _, ok := b.allowed[canonical]; !ok {
		return nil, fmt.Errorf("TCP destination %q is not allowlisted", canonical)
	}
	host, port, _ := net.SplitHostPort(canonical)
	dialCtx, cancel := context.WithTimeout(ctx, b.client.timeout)
	defer cancel()
	addresses, err := b.client.resolvePublic(dialCtx, host)
	if err != nil {
		return nil, err
	}
	var lastErr error
	for _, ip := range addresses {
		connection, dialErr := b.client.dialer.DialContext(dialCtx, network, net.JoinHostPort(ip.String(), port))
		if dialErr == nil {
			return connection, nil
		}
		lastErr = dialErr
		if dialCtx.Err() != nil {
			return nil, dialCtx.Err()
		}
	}
	if lastErr == nil {
		lastErr = errors.New("TCP destination resolved to no IP addresses")
	}
	return nil, lastErr
}

func (c *Client) resolvePublic(ctx context.Context, host string) ([]netip.Addr, error) {
	if literal, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		literal = literal.Unmap()
		if !isPublicIP(literal) {
			return nil, errors.New("TCP destination resolved to a non-public IP")
		}
		return []netip.Addr{literal}, nil
	}
	resolved, err := c.resolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, fmt.Errorf("resolve TCP destination: %w", err)
	}
	if len(resolved) == 0 {
		return nil, errors.New("TCP destination resolved to no IP addresses")
	}
	addresses := make([]netip.Addr, 0, len(resolved))
	for _, address := range resolved {
		address = address.Unmap()
		if !isPublicIP(address) {
			return nil, errors.New("TCP destination resolved to a non-public IP")
		}
		addresses = append(addresses, address)
	}
	return addresses, nil
}

func normalizeAddress(raw string) (string, error) {
	host, port, err := net.SplitHostPort(strings.TrimSpace(raw))
	if err != nil || !validHost(host) {
		return "", errors.New("TCP destination must contain a valid host and explicit port")
	}
	value, err := strconv.ParseUint(port, 10, 16)
	if err != nil || value == 0 {
		return "", errors.New("TCP destination port is invalid")
	}
	return net.JoinHostPort(strings.ToLower(strings.TrimSuffix(host, ".")), strconv.FormatUint(value, 10)), nil
}

func validHost(host string) bool {
	if host == "" || strings.ContainsAny(host, "%/\\") {
		return false
	}
	if ip, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		return ip.IsValid()
	}
	if len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(strings.TrimSuffix(strings.ToLower(host), "."), ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, char := range label {
			if !((char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') || char == '-') {
				return false
			}
		}
	}
	return true
}

func isPublicIP(ip netip.Addr) bool {
	if !ip.IsValid() || ip.Is4In6() || !ip.IsGlobalUnicast() ||
		ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() ||
		ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	blocked := []netip.Prefix{
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("240.0.0.0/4"),
		netip.MustParsePrefix("2001:db8::/32"),
		netip.MustParsePrefix("fc00::/7"),
		netip.MustParsePrefix("fe80::/10"),
		netip.MustParsePrefix("ff00::/8"),
	}
	for _, prefix := range blocked {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}
