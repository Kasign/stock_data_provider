package bootstrap

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	marketdatabootstrap "example.com/stock-analysis-flow/internal/marketdata/bootstrap"
	marketdataprovider "example.com/stock-analysis-flow/internal/marketdata/provider"
	marketdatatransport "example.com/stock-analysis-flow/internal/marketdata/transport"
	platformhttpclient "example.com/stock-analysis-flow/internal/platform/httpclient"
	"example.com/stock-analysis-flow/internal/server/resources"
)

func newMarketDataDependencies(shared *resources.Resources) (marketdatabootstrap.Dependencies, error) {
	if shared == nil || shared.HTTPClient == nil {
		return marketdatabootstrap.Dependencies{}, errors.New("Root shared Platform HTTP Client is required by Market Data")
	}
	return marketdatabootstrap.Dependencies{
		RequireEgressDependencies: true,
		BindHTTPDestination: func(raw, dependency string) (marketdataprovider.HTTPDoer, error) {
			u, err := url.Parse(strings.TrimSpace(raw))
			if err != nil || u == nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
				return nil, fmt.Errorf("invalid Market Data endpoint for %s", dependency)
			}
			port := uint16(443)
			if u.Scheme == "http" {
				port = 80
			}
			if explicit := u.Port(); explicit != "" {
				parsed, parseErr := strconv.ParseUint(explicit, 10, 16)
				if parseErr != nil || parsed == 0 {
					return nil, fmt.Errorf("invalid Market Data endpoint port for %s", dependency)
				}
				port = uint16(parsed)
			}
			return shared.BindHTTPDestination(platformhttpclient.DestinationPolicy{
				Dependency: dependency,
				AllowedHosts: []string{
					strings.ToLower(u.Hostname()),
				},
				AllowedPorts:   []uint16{port},
				AllowHTTP:      u.Scheme == "http",
				AllowRedirects: false,
				Idempotent:     true,
			})
		},
		BindTCPDestinations: func(addresses []string) (marketdatatransport.DialContextFunc, error) {
			bound, err := shared.BindTCPDestinations(addresses)
			if err != nil {
				return nil, err
			}
			return marketdatatransport.DialContextFunc(bound), nil
		},
	}, nil
}
