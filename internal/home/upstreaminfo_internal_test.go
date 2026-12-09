package home

import (
	"context"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/AdguardTeam/AdGuardHome/internal/whois"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubRoundTripper func(req *http.Request) (*http.Response, error)

func (f stubRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func stubResp(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestExtractPoPFromServerID(t *testing.T) {
	t.Parallel()

	pop, loc, ok := extractPoPFromServerID("viettel-sgn-1")
	require.True(t, ok)
	assert.Equal(t, "SGN", pop)
	assert.Equal(t, "Ho Chi Minh City", loc.city)
	assert.Equal(t, "VN", loc.countryCode)

	pop, loc, ok = extractPoPFromServerID("res724.qsin6")
	require.True(t, ok)
	assert.Equal(t, "SIN", pop)
	assert.Equal(t, "Singapore", loc.city)
	assert.Equal(t, "SG", loc.countryCode)

	pop, loc, ok = extractPoPFromServerID("hkg13")
	require.True(t, ok)
	assert.Equal(t, "HKG", pop)
	assert.Equal(t, "Hong Kong", loc.city)

	_, _, ok = extractPoPFromServerID("unknown-server-99")
	assert.False(t, ok)
}

func TestResolveUpstreamsInfo(t *testing.T) {
	t.Parallel()

	deps := &upstreamResolverDeps{
		httpClient: &http.Client{
			Transport: stubRoundTripper(func(req *http.Request) (*http.Response, error) {
				switch req.URL.Host {
				case "test.nextdns.io":
					return stubResp(http.StatusOK, `{"status":"ok","destIP":"27.71.27.231","server":"viettel-sgn-1"}`), nil
				case "cloudflare-dns.com":
					return stubResp(http.StatusOK, "fl=1f2\nh=cloudflare-dns.com\ncolo=HKG\n"), nil
				default:
					return stubResp(http.StatusNotFound, ""), nil
				}
			}),
		},
		queryID: func(_ context.Context, ups string) (string, error) {
			if strings.Contains(ups, "quad9") {
				return "res724.qsin6", nil
			}
			return "", nil
		},
		resolveIP: func(_ context.Context, host string) (netip.Addr, error) {
			if strings.Contains(host, "quad9") {
				return netip.MustParseAddr("9.9.9.10"), nil
			}
			return netip.MustParseAddr("1.1.1.1"), nil
		},
		lookupGeo: func(_ context.Context, ip netip.Addr) (*whois.Info, error) {
			switch ip.String() {
			case "27.71.27.231":
				return &whois.Info{
					City:        "Ho Chi Minh City",
					Country:     "Viet Nam",
					CountryCode: "VN",
					ISP:         "Viettel Group",
					ASN:         "AS7552",
				}, nil
			case "9.9.9.10":
				return &whois.Info{
					City:        "Berkeley",
					Country:     "United States",
					CountryCode: "US",
					ISP:         "Quad9",
					ASN:         "AS19281",
				}, nil
			default:
				return &whois.Info{
					City:        "Sydney",
					Country:     "Australia",
					CountryCode: "AU",
					ISP:         "Cloudflare, Inc.",
					ASN:         "AS13335",
				}, nil
			}
		},
	}

	got := resolveUpstreamsInfo(context.Background(), []string{
		"https://dns.nextdns.io:443/54ffe5",
		"https://dns10.quad9.net:443/dns-query",
		"https://cloudflare-dns.com/dns-query",
	}, deps)

	nd := got["https://dns.nextdns.io:443/54ffe5"]
	require.NotNil(t, nd)
	assert.Equal(t, "NextDNS", nd.Provider)
	assert.Equal(t, "SGN", nd.PoP)
	assert.Equal(t, "viettel-sgn-1", nd.ServerID)
	assert.Equal(t, "Ho Chi Minh City", nd.City)
	assert.Equal(t, "VN", nd.CountryCode)
	assert.Equal(t, "Viettel Group", nd.ISP)

	// Quad9 should preserve Singapore PoP from id.server instead of GeoIP US HQ.
	q9 := got["https://dns10.quad9.net:443/dns-query"]
	require.NotNil(t, q9)
	assert.Equal(t, "Quad9", q9.Provider)
	assert.Equal(t, "SIN", q9.PoP)
	assert.Equal(t, "res724.qsin6", q9.ServerID)
	assert.Equal(t, "Singapore", q9.City)
	assert.Equal(t, "SG", q9.CountryCode)
	assert.Equal(t, "Quad9", q9.ISP)
	assert.Equal(t, "AS19281", q9.ASN)

	cf := got["https://cloudflare-dns.com/dns-query"]
	require.NotNil(t, cf)
	assert.Equal(t, "Cloudflare", cf.Provider)
	assert.Equal(t, "HKG", cf.PoP)
	assert.Equal(t, "Hong Kong", cf.City)
	assert.Equal(t, "HK", cf.CountryCode)
}

func TestExtractGoogle1e100PoP(t *testing.T) {
	t.Parallel()

	pop, loc, ok := extractGoogle1e100PoP("sin11s02-in-f4.1e100.net.")
	require.True(t, ok)
	assert.Equal(t, "SIN", pop)
	assert.Equal(t, "Singapore", loc.city)
	assert.Equal(t, "SG", loc.countryCode)

	_, _, ok = extractGoogle1e100PoP("dns.google")
	assert.False(t, ok)
}

func TestCloudflareTraceIPv4Fallback(t *testing.T) {
	t.Parallel()

	deps := &upstreamResolverDeps{
		httpClient: &http.Client{
			Transport: stubRoundTripper(func(req *http.Request) (*http.Response, error) {
				if req.URL.Host == "cloudflare-dns.com" {
					return nil, context.DeadlineExceeded
				}
				if req.URL.Host == "1.1.1.1" {
					return stubResp(http.StatusOK, "colo=SGN\n"), nil
				}
				return stubResp(http.StatusNotFound, ""), nil
			}),
		},
	}

	got := resolveUpstreamsInfo(context.Background(), []string{"1.1.1.1"}, deps)
	cf := got["1.1.1.1"]
	require.NotNil(t, cf)
	assert.Equal(t, "Cloudflare", cf.Provider)
	assert.Equal(t, "SGN", cf.PoP)
	assert.Equal(t, "Ho Chi Minh City", cf.City)
	assert.Equal(t, "VN", cf.CountryCode)
}
