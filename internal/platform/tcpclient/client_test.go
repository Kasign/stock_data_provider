package tcpclient

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
)

type testResolver struct {
	addresses []netip.Addr
	err       error
}

func (r testResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return r.addresses, r.err
}

type testDialer struct {
	calls   int
	network string
	address string
	err     error
}

func (d *testDialer) DialContext(_ context.Context, network, address string) (net.Conn, error) {
	d.calls++
	d.network = network
	d.address = address
	return nil, d.err
}

func TestBindRequiresExactExplicitAddressAllowlist(t *testing.T) {
	client, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Bind(DestinationPolicy{
		Dependency:       "marketdata.tcp",
		AllowedAddresses: []string{"example.com"},
	}); err == nil {
		t.Fatal("address without explicit port must be rejected")
	}
}

func TestBoundDialerRejectsUnlistedDestination(t *testing.T) {
	client, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	bound, err := client.Bind(DestinationPolicy{
		Dependency:       "marketdata.tcp",
		AllowedAddresses: []string{"example.com:7709"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bound.DialContext(context.Background(), "tcp", "other.example.com:7709"); err == nil {
		t.Fatal("unlisted TCP destination must be rejected")
	}
}

func TestBoundDialerRejectsNonPublicDNSAnswer(t *testing.T) {
	dialer := &testDialer{err: errors.New("dial should not be reached")}
	client, err := New(Config{
		Resolver: testResolver{addresses: []netip.Addr{
			netip.MustParseAddr("8.8.8.8"),
			netip.MustParseAddr("10.0.0.1"),
		}},
		Dialer: dialer,
	})
	if err != nil {
		t.Fatal(err)
	}
	bound, err := client.Bind(DestinationPolicy{
		Dependency:       "marketdata.tcp",
		AllowedAddresses: []string{"example.com:7709"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bound.DialContext(context.Background(), "tcp", "example.com:7709"); err == nil {
		t.Fatal("mixed public/private DNS answers must be rejected")
	}
	if dialer.calls != 0 {
		t.Fatal("dialer must not run when any DNS answer is non-public")
	}
}

func TestBoundDialerPinsResolvedPublicAddress(t *testing.T) {
	dialErr := errors.New("expected fake dial result")
	dialer := &testDialer{err: dialErr}
	client, err := New(Config{
		Resolver: testResolver{addresses: []netip.Addr{netip.MustParseAddr("8.8.8.8")}},
		Dialer:   dialer,
	})
	if err != nil {
		t.Fatal(err)
	}
	bound, err := client.Bind(DestinationPolicy{
		Dependency:       "marketdata.tcp",
		AllowedAddresses: []string{"example.com:7709"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = bound.DialContext(context.Background(), "tcp", "example.com:7709")
	if !errors.Is(err, dialErr) {
		t.Fatalf("DialContext() error = %v, want fake dial error", err)
	}
	if dialer.calls != 1 || dialer.address != "8.8.8.8:7709" {
		t.Fatalf("dial target = %s, calls = %d", dialer.address, dialer.calls)
	}
}

func TestBoundDialerRejectsNonTCPNetwork(t *testing.T) {
	client, err := New(Config{})
	if err != nil {
		t.Fatal(err)
	}
	bound, err := client.Bind(DestinationPolicy{
		Dependency:       "marketdata.tcp",
		AllowedAddresses: []string{"example.com:7709"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bound.DialContext(context.Background(), "udp", "example.com:7709"); err == nil {
		t.Fatal("non-TCP network must be rejected")
	}
}
