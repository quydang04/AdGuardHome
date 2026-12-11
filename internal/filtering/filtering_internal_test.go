package filtering

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/AdguardTeam/AdGuardHome/internal/aghtest"
	"github.com/AdguardTeam/AdGuardHome/internal/filtering/hashprefix"
	"github.com/AdguardTeam/AdGuardHome/internal/filtering/rulelist"
	"github.com/AdguardTeam/golibs/logutil/slogutil"
	"github.com/AdguardTeam/golibs/netutil"
	"github.com/AdguardTeam/golibs/testutil"
	"github.com/AdguardTeam/urlfilter/rules"
	"github.com/miekg/dns"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testTimeout is a common timeout for tests.
const testTimeout = 1 * time.Second

const (
	sbBlocked = "wmconvirus.narod.ru"
	pcBlocked = "pornhub.com"
)

// testLogger is the common logger for tests.
var testLogger = slogutil.NewDiscardLogger()

// Helpers.

func newForTest(t testing.TB, c *Config, filters []Filter) (f *DNSFilter, setts *Settings) {
	setts = &Settings{
		ProtectionEnabled: true,
		FilteringEnabled:  true,
	}
	if c != nil {
		c.Logger = cmp.Or(c.Logger, testLogger)
		c.SafeBrowsingCacheSize = 10000
		c.ParentalCacheSize = 10000
		c.SafeSearchCacheSize = 1000
		c.CacheTime = 30
		setts.SafeSearchEnabled = c.SafeSearchConf.Enabled
		setts.SafeBrowsingEnabled = c.SafeBrowsingEnabled
		setts.ParentalEnabled = c.ParentalEnabled
	} else {
		// It must not be nil.
		c = &Config{
			Logger:          testLogger,
			RewritesEnabled: true,
		}
	}
	f, err := New(c, filters)
	require.NoError(t, err)

	return f, setts
}

func newChecker(host string) Checker {
	return hashprefix.New(&hashprefix.Config{
		Logger:    testLogger,
		CacheTime: 10,
		CacheSize: 100000,
		Upstream:  aghtest.NewBlockUpstream(host, true),
	})
}

func (d *DNSFilter) checkMatch(tb testing.TB, hostname string, setts *Settings) {
	tb.Helper()

	res, err := d.CheckHost(hostname, dns.TypeA, setts)
	require.NoErrorf(tb, err, "host %q", hostname)

	assert.Truef(tb, res.IsFiltered, "host %q", hostname)
}

func (d *DNSFilter) checkMatchIP(tb testing.TB, hostname, ip string, qtype uint16, setts *Settings) {
	tb.Helper()

	res, err := d.CheckHost(hostname, qtype, setts)
	require.NoErrorf(tb, err, "host %q", hostname, err)
	require.NotEmpty(tb, res.Rules, "host %q", hostname)

	assert.Truef(tb, res.IsFiltered, "host %q", hostname)

	r := res.Rules[0]
	require.NotNilf(tb, r.IP, "Expected ip %s to match, actual: %v", ip, r.IP)

	assert.Equalf(tb, ip, r.IP.String(), "host %q", hostname)
}

func (d *DNSFilter) checkMatchEmpty(tb testing.TB, hostname string, setts *Settings) {
	tb.Helper()

	res, err := d.CheckHost(hostname, dns.TypeA, setts)
	require.NoErrorf(tb, err, "host %q", hostname)

	assert.Falsef(tb, res.IsFiltered, "host %q", hostname)
}

func TestDNSFilter_CheckHost_hostRules(t *testing.T) {
	addr := "216.239.38.120"
	addr6 := "::1"
	text := fmt.Sprintf(`  %s  google.com www.google.com   # enforce google's safesearch
%s  ipv6.com
0.0.0.0 block.com
0.0.0.1 host2
0.0.0.2 host2
::1 host2
`,
		addr, addr6)
	filters := []Filter{{
		ID: 0, Data: []byte(text),
	}}
	d, setts := newForTest(t, nil, filters)
	t.Cleanup(d.Close)

	d.checkMatchIP(t, "google.com", addr, dns.TypeA, setts)
	d.checkMatchIP(t, "www.google.com", addr, dns.TypeA, setts)
	d.checkMatchEmpty(t, "subdomain.google.com", setts)
	d.checkMatchEmpty(t, "example.org", setts)

	// IPv4 match.
	d.checkMatchIP(t, "block.com", "0.0.0.0", dns.TypeA, setts)

	// Empty IPv6.
	res, err := d.CheckHost("block.com", dns.TypeAAAA, setts)
	require.NoError(t, err)

	assert.True(t, res.IsFiltered)

	require.Len(t, res.Rules, 1)

	assert.Equal(t, "0.0.0.0 block.com", res.Rules[0].Text)
	assert.Empty(t, res.Rules[0].IP)

	// IPv6 match.
	d.checkMatchIP(t, "ipv6.com", addr6, dns.TypeAAAA, setts)

	// Empty IPv4.
	res, err = d.CheckHost("ipv6.com", dns.TypeA, setts)
	require.NoError(t, err)

	assert.True(t, res.IsFiltered)

	require.Len(t, res.Rules, 1)

	assert.Equal(t, "::1  ipv6.com", res.Rules[0].Text)
	assert.Empty(t, res.Rules[0].IP)

	// Two IPv4, both must be returned.
	res, err = d.CheckHost("host2", dns.TypeA, setts)
	require.NoError(t, err)

	assert.True(t, res.IsFiltered)

	require.Len(t, res.Rules, 2)

	assert.Equal(t, res.Rules[0].IP, netip.AddrFrom4([4]byte{0, 0, 0, 1}))
	assert.Equal(t, res.Rules[1].IP, netip.AddrFrom4([4]byte{0, 0, 0, 2}))

	// One IPv6 address.
	res, err = d.CheckHost("host2", dns.TypeAAAA, setts)
	require.NoError(t, err)

	assert.True(t, res.IsFiltered)

	require.Len(t, res.Rules, 1)

	assert.Equal(t, res.Rules[0].IP, netutil.IPv6Localhost())
}

// Safe Browsing.

func TestSafeBrowsing(t *testing.T) {
	logOutput := &bytes.Buffer{}
	sbChecker := newChecker(sbBlocked)

	d, setts := newForTest(t, &Config{
		Logger: slogutil.New(&slogutil.Config{
			Level:        slogutil.LevelDebug,
			Output:       logOutput,
			Format:       slogutil.FormatDefault,
			AddTimestamp: false,
		}),
		SafeBrowsingEnabled: true,
		SafeBrowsingChecker: sbChecker,
	}, nil)
	t.Cleanup(d.Close)

	d.checkMatch(t, sbBlocked, setts)

	require.Contains(t, logOutput.String(), fmt.Sprintf("safebrowsing lookup host=%s", sbBlocked))

	d.checkMatch(t, "test."+sbBlocked, setts)
	d.checkMatchEmpty(t, "yandex.ru", setts)
	d.checkMatchEmpty(t, pcBlocked, setts)

	// Cached result.
	d.checkMatch(t, sbBlocked, setts)
	d.checkMatchEmpty(t, pcBlocked, setts)
}

func TestParallelSB(t *testing.T) {
	d, setts := newForTest(t, &Config{
		SafeBrowsingEnabled: true,
		SafeBrowsingChecker: newChecker(sbBlocked),
	}, nil)
	t.Cleanup(d.Close)

	t.Run("group", func(t *testing.T) {
		for i := range 100 {
			t.Run(fmt.Sprintf("aaa%d", i), func(t *testing.T) {
				t.Parallel()
				d.checkMatch(t, sbBlocked, setts)
				d.checkMatch(t, "test."+sbBlocked, setts)
				d.checkMatchEmpty(t, "yandex.ru", setts)
				d.checkMatchEmpty(t, pcBlocked, setts)
			})
		}
	})
}

// Parental.

func TestParentalControl(t *testing.T) {
	logOutput := &bytes.Buffer{}

	d, setts := newForTest(t, &Config{
		Logger: slogutil.New(&slogutil.Config{
			Level:        slogutil.LevelDebug,
			Output:       logOutput,
			Format:       slogutil.FormatDefault,
			AddTimestamp: false,
		}),
		ParentalEnabled:        true,
		ParentalControlChecker: newChecker(pcBlocked),
	}, nil)
	t.Cleanup(d.Close)

	d.checkMatch(t, pcBlocked, setts)
	require.Contains(t, logOutput.String(), fmt.Sprintf("parental lookup host=%s", pcBlocked))

	d.checkMatch(t, "www."+pcBlocked, setts)
	d.checkMatchEmpty(t, "www.yandex.ru", setts)
	d.checkMatchEmpty(t, "yandex.ru", setts)
	d.checkMatchEmpty(t, "api.jquery.com", setts)

	// Test cached result.
	d.checkMatch(t, pcBlocked, setts)
	d.checkMatchEmpty(t, "yandex.ru", setts)
}

// Filtering.

func TestMatching(t *testing.T) {
	const nl = "\n"
	const (
		blockingRules  = `||example.org^` + nl
		allowlistRules = `||example.org^` + nl + `@@||test.example.org` + nl
		importantRules = `@@||example.org^` + nl + `||test.example.org^$important` + nl
		regexRules     = `/example\.org/` + nl + `@@||test.example.org^` + nl
		maskRules      = `test*.example.org^` + nl + `exam*.com` + nl
		dnstypeRules   = `||example.org^$dnstype=AAAA` + nl + `@@||test.example.org^` + nl
	)
	testCases := []struct {
		name           string
		rules          string
		host           string
		wantReason     Reason
		wantIsFiltered bool
		wantDNSType    uint16
	}{{
		name:           "sanity",
		rules:          "||doubleclick.net^",
		host:           "www.doubleclick.net",
		wantIsFiltered: true,
		wantReason:     FilteredBlockList,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "sanity",
		rules:          "||doubleclick.net^",
		host:           "nodoubleclick.net",
		wantIsFiltered: false,
		wantReason:     NotFilteredNotFound,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "sanity",
		rules:          "||doubleclick.net^",
		host:           "doubleclick.net.ru",
		wantIsFiltered: false,
		wantReason:     NotFilteredNotFound,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "sanity",
		rules:          "||doubleclick.net^",
		host:           sbBlocked,
		wantIsFiltered: false,
		wantReason:     NotFilteredNotFound,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "blocking",
		rules:          blockingRules,
		host:           "example.org",
		wantIsFiltered: true,
		wantReason:     FilteredBlockList,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "blocking",
		rules:          blockingRules,
		host:           "test.example.org",
		wantIsFiltered: true,
		wantReason:     FilteredBlockList,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "blocking",
		rules:          blockingRules,
		host:           "test.test.example.org",
		wantIsFiltered: true,
		wantReason:     FilteredBlockList,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "blocking",
		rules:          blockingRules,
		host:           "testexample.org",
		wantIsFiltered: false,
		wantReason:     NotFilteredNotFound,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "blocking",
		rules:          blockingRules,
		host:           "onemoreexample.org",
		wantIsFiltered: false,
		wantReason:     NotFilteredNotFound,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "allowlist",
		rules:          allowlistRules,
		host:           "example.org",
		wantIsFiltered: true,
		wantReason:     FilteredBlockList,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "allowlist",
		rules:          allowlistRules,
		host:           "test.example.org",
		wantIsFiltered: false,
		wantReason:     NotFilteredAllowList,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "allowlist",
		rules:          allowlistRules,
		host:           "test.test.example.org",
		wantIsFiltered: false,
		wantReason:     NotFilteredAllowList,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "allowlist",
		rules:          allowlistRules,
		host:           "testexample.org",
		wantIsFiltered: false,
		wantReason:     NotFilteredNotFound,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "allowlist",
		rules:          allowlistRules,
		host:           "onemoreexample.org",
		wantIsFiltered: false,
		wantReason:     NotFilteredNotFound,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "important",
		rules:          importantRules,
		host:           "example.org",
		wantIsFiltered: false,
		wantReason:     NotFilteredAllowList,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "important",
		rules:          importantRules,
		host:           "test.example.org",
		wantIsFiltered: true,
		wantReason:     FilteredBlockList,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "important",
		rules:          importantRules,
		host:           "test.test.example.org",
		wantIsFiltered: true,
		wantReason:     FilteredBlockList,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "important",
		rules:          importantRules,
		host:           "testexample.org",
		wantIsFiltered: false,
		wantReason:     NotFilteredNotFound,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "important",
		rules:          importantRules,
		host:           "onemoreexample.org",
		wantIsFiltered: false,
		wantReason:     NotFilteredNotFound,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "regex",
		rules:          regexRules,
		host:           "example.org",
		wantIsFiltered: true,
		wantReason:     FilteredBlockList,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "regex",
		rules:          regexRules,
		host:           "test.example.org",
		wantIsFiltered: false,
		wantReason:     NotFilteredAllowList,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "regex",
		rules:          regexRules,
		host:           "test.test.example.org",
		wantIsFiltered: false,
		wantReason:     NotFilteredAllowList,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "regex",
		rules:          regexRules,
		host:           "testexample.org",
		wantIsFiltered: true,
		wantReason:     FilteredBlockList,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "regex",
		rules:          regexRules,
		host:           "onemoreexample.org",
		wantIsFiltered: true,
		wantReason:     FilteredBlockList,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "mask",
		rules:          maskRules,
		host:           "test.example.org",
		wantIsFiltered: true,
		wantReason:     FilteredBlockList,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "mask",
		rules:          maskRules,
		host:           "test2.example.org",
		wantIsFiltered: true,
		wantReason:     FilteredBlockList,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "mask",
		rules:          maskRules,
		host:           "example.com",
		wantIsFiltered: true,
		wantReason:     FilteredBlockList,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "mask",
		rules:          maskRules,
		host:           "exampleeee.com",
		wantIsFiltered: true,
		wantReason:     FilteredBlockList,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "mask",
		rules:          maskRules,
		host:           "onemoreexamsite.com",
		wantIsFiltered: true,
		wantReason:     FilteredBlockList,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "mask",
		rules:          maskRules,
		host:           "example.org",
		wantIsFiltered: false,
		wantReason:     NotFilteredNotFound,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "mask",
		rules:          maskRules,
		host:           "testexample.org",
		wantIsFiltered: false,
		wantReason:     NotFilteredNotFound,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "mask",
		rules:          maskRules,
		host:           "example.co.uk",
		wantIsFiltered: false,
		wantReason:     NotFilteredNotFound,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "dnstype",
		rules:          dnstypeRules,
		host:           "onemoreexample.org",
		wantIsFiltered: false,
		wantReason:     NotFilteredNotFound,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "dnstype",
		rules:          dnstypeRules,
		host:           "example.org",
		wantIsFiltered: false,
		wantReason:     NotFilteredNotFound,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "dnstype",
		rules:          dnstypeRules,
		host:           "example.org",
		wantIsFiltered: true,
		wantReason:     FilteredBlockList,
		wantDNSType:    dns.TypeAAAA,
	}, {
		name:           "dnstype",
		rules:          dnstypeRules,
		host:           "test.example.org",
		wantIsFiltered: false,
		wantReason:     NotFilteredAllowList,
		wantDNSType:    dns.TypeA,
	}, {
		name:           "dnstype",
		rules:          dnstypeRules,
		host:           "test.example.org",
		wantIsFiltered: false,
		wantReason:     NotFilteredAllowList,
		wantDNSType:    dns.TypeAAAA,
	}}
	for _, tc := range testCases {
		t.Run(fmt.Sprintf("%s-%s", tc.name, tc.host), func(t *testing.T) {
			filters := []Filter{{ID: 0, Data: []byte(tc.rules)}}
			d, setts := newForTest(t, nil, filters)
			t.Cleanup(d.Close)

			res, err := d.CheckHost(tc.host, tc.wantDNSType, setts)
			require.NoError(t, err)

			assert.Equalf(t, tc.wantIsFiltered, res.IsFiltered, "Hostname %s has wrong result (%v must be %v)", tc.host, res.IsFiltered, tc.wantIsFiltered)
			assert.Equalf(t, tc.wantReason, res.Reason, "Hostname %s has wrong reason (%v must be %v)", tc.host, res.Reason, tc.wantReason)
		})
	}
}

func TestWhitelist(t *testing.T) {
	rules := `||host1^
||host2^
`
	filters := []Filter{{
		ID: 0, Data: []byte(rules),
	}}

	whiteRules := `||host1^
||host3^
`
	whiteFilters := []Filter{{
		ID: 0, Data: []byte(whiteRules),
	}}
	d, setts := newForTest(t, nil, filters)

	ctx := testutil.ContextWithTimeout(t, testTimeout)
	err := d.setFilters(ctx, filters, whiteFilters, false)
	require.NoError(t, err)

	t.Cleanup(d.Close)

	// Matched by white filter.
	res, err := d.CheckHost("host1", dns.TypeA, setts)
	require.NoError(t, err)

	assert.False(t, res.IsFiltered)
	assert.Equal(t, res.Reason, NotFilteredAllowList)

	require.Len(t, res.Rules, 1)

	assert.Equal(t, "||host1^", res.Rules[0].Text)

	// Not matched by white filter, but matched by block filter.
	res, err = d.CheckHost("host2", dns.TypeA, setts)
	require.NoError(t, err)

	assert.True(t, res.IsFiltered)
	assert.Equal(t, res.Reason, FilteredBlockList)

	require.Len(t, res.Rules, 1)

	assert.Equal(t, "||host2^", res.Rules[0].Text)
}

// Client Settings.

func applyClientSettings(setts *Settings) {
	setts.FilteringEnabled = false
	setts.ParentalEnabled = false
	setts.SafeBrowsingEnabled = true

	rule, _ := rules.NewNetworkRule("||facebook.com^", 0)
	s := ServiceEntry{}
	s.Name = "facebook"
	s.Rules = []*rules.NetworkRule{rule}
	setts.ServicesRules = append(setts.ServicesRules, s)
}

func TestClientSettings(t *testing.T) {
	d, setts := newForTest(t,
		&Config{
			ParentalEnabled:        true,
			SafeBrowsingEnabled:    false,
			SafeBrowsingChecker:    newChecker(sbBlocked),
			ParentalControlChecker: newChecker(pcBlocked),
		},
		[]Filter{{
			ID: 0, Data: []byte("||example.org^\n"),
		}},
	)
	t.Cleanup(d.Close)

	type testCase struct {
		name       string
		host       string
		before     bool
		wantReason Reason
	}
	testCases := []testCase{{
		name:       "filters",
		host:       "example.org",
		before:     true,
		wantReason: FilteredBlockList,
	}, {
		name:       "parental",
		host:       pcBlocked,
		before:     true,
		wantReason: FilteredParental,
	}, {
		name:       "safebrowsing",
		host:       sbBlocked,
		before:     false,
		wantReason: FilteredSafeBrowsing,
	}, {
		name:       "additional_rules",
		host:       "facebook.com",
		before:     false,
		wantReason: FilteredBlockedService,
	}}

	makeTester := func(tc testCase, before bool) func(t *testing.T) {
		return func(t *testing.T) {
			t.Helper()

			r, err := d.CheckHost(tc.host, dns.TypeA, setts)
			require.NoError(t, err)

			if before {
				assert.True(t, r.IsFiltered)
				assert.Equal(t, tc.wantReason, r.Reason)
			} else {
				assert.False(t, r.IsFiltered)
			}
		}
	}

	// Check behaviour without any per-client settings, then apply per-client
	// settings and check behavior once again.
	for _, tc := range testCases {
		t.Run(tc.name, makeTester(tc, tc.before))
	}

	applyClientSettings(setts)

	for _, tc := range testCases {
		t.Run(tc.name, makeTester(tc, !tc.before))
	}
}

func TestBlockedServices_HardBlock(t *testing.T) {
	ctx := testutil.ContextWithTimeout(t, testTimeout)
	InitModule(ctx, testLogger)

	d, setts := newForTest(t, &Config{
		Logger:          testLogger,
		RewritesEnabled: true,
		Rewrites: []*LegacyRewrite{{
			Domain: "youtube.com",
			Answer: "1.2.3.4",
			Type:   dns.TypeA,
		}},
	}, []Filter{{
		ID:   0,
		Data: []byte("@@||youtube.com^\n@@||dns.google^\n"),
	}})
	t.Cleanup(d.Close)

	// Empty blocked services list must not trigger anti-bypass.
	d.ApplyBlockedServicesList(setts, nil)
	res, err := d.CheckHost("dns.google", dns.TypeA, setts)
	require.NoError(t, err)
	assert.False(t, res.IsFiltered)

	// Enabling a blocked service must override allowlists, rewrites, CNAME/HTTPS
	// target checks, and automatically block DoH/canary/VPN bypass domains.
	d.ApplyBlockedServicesList(setts, []string{"youtube"})

	for _, host := range []string{"youtube.com", "www.youtube.com"} {
		res, err = d.CheckHost(host, dns.TypeA, setts)
		require.NoError(t, err)
		assert.True(t, res.IsFiltered, host)
		assert.Equal(t, FilteredBlockedService, res.Reason)
		assert.Equal(t, "youtube", res.ServiceName)

		res, err = d.CheckHostRules(host, dns.TypeCNAME, setts)
		require.NoError(t, err)
		assert.True(t, res.IsFiltered, host)
		assert.Equal(t, FilteredBlockedService, res.Reason)
	}

	bypassHosts := []string{
		"dns.google",
		"cloudflare-dns.com",
		"use-application-dns.net",
		"mask.icloud.com",
		"mask-h2.icloud.com",
		"_dns.resolver.arpa",
		"engage.cloudflareclient.com",
		"nordvpn.com",
	}
	for _, host := range bypassHosts {
		res, err = d.CheckHost(host, dns.TypeHTTPS, setts)
		require.NoError(t, err)
		assert.True(t, res.IsFiltered, host)
		assert.Equal(t, FilteredBlockedService, res.Reason)
		assert.Equal(t, AntiBypassServiceID, res.ServiceName)
	}

	// Turning protection off disables hard-blocking immediately.
	setts.ProtectionEnabled = false
	res, err = d.CheckHost("youtube.com", dns.TypeA, setts)
	require.NoError(t, err)
	assert.False(t, res.IsFiltered)

	res, err = d.CheckHost("dns.google", dns.TypeA, setts)
	require.NoError(t, err)
	assert.False(t, res.IsFiltered)
}

func TestBlockedServices_RuleIntegrity(t *testing.T) {
	ctx := testutil.ContextWithTimeout(t, testTimeout)
	InitModule(ctx, testLogger)

	require.Len(t, blockedServices, 71)

	validGroups := make(map[string]struct{}, len(serviceGroups))
	for _, g := range serviceGroups {
		validGroups[g.ID] = struct{}{}
	}

	for _, s := range blockedServices {
		assert.NotEmpty(t, s.ID)
		assert.NotEmpty(t, s.Rules, "service %s must have rules", s.ID)
		_, ok := validGroups[s.GroupID]
		assert.True(t, ok, "service %s has unknown group %q", s.ID, s.GroupID)

		seen := make(map[string]struct{}, len(s.Rules))
		for _, text := range s.Rules {
			_, dup := seen[text]
			assert.False(t, dup, "service %s has duplicate rule %q", s.ID, text)
			seen[text] = struct{}{}

			if strings.HasPrefix(text, "||") {
				assert.Contains(t, text, "^", "service %s has malformed rule %q missing caret", s.ID, text)
			}

			_, err := rules.NewNetworkRule(text, rulelist.IDBlockedService)
			require.NoError(t, err, "service %s rule %q failed to parse", s.ID, text)
		}
	}

	antiBypassSeen := make(map[string]struct{}, len(antiBypassRuleTexts))
	for _, text := range antiBypassRuleTexts {
		_, dup := antiBypassSeen[text]
		assert.False(t, dup, "duplicate anti-bypass rule %q", text)
		antiBypassSeen[text] = struct{}{}

		if strings.HasPrefix(text, "||") {
			assert.Contains(t, text, "^", "malformed anti-bypass rule %q missing caret", text)
		}

		_, err := rules.NewNetworkRule(text, rulelist.IDBlockedService)
		require.NoError(t, err, "anti-bypass rule %q failed to parse", text)
	}

	// Verify serviceRuleMatcher produces identical decisions to linear
	// rule.Match iteration across matching, subdomain, and non-matching hosts.
	probeHosts := []string{
		"tiktok.com",
		"api.tiktokv.com",
		"v16.tiktokcdn.com",
		"youtube.com",
		"www.youtube.com",
		"zalo.me",
		"chat.zdn.vn",
		"mask-canary.icloud.com",
		"dns.google",
		"evil-tiktok.com",
		"notzalo.me",
		"youtube.example.com",
		"example.com",
		"google.com",
	}
	for _, s := range blockedServices {
		netRules := serviceRules[s.ID]
		matcher := serviceMatchers[s.ID]
		require.NotNil(t, matcher, "missing matcher for %s", s.ID)

		for _, h := range probeHosts {
			req := rules.NewRequestForHostname(h)
			req.DNSType = dns.TypeA

			wantMatched := false
			for _, r := range netRules {
				if r.Match(req) {
					wantMatched = true

					break
				}
			}

			gotRule := matcher.match(h, req)
			assert.Equal(t, wantMatched, gotRule != nil, "svc=%s host=%s", s.ID, h)
		}
	}

	for _, tc := range []struct {
		pattern string
		wantDom string
		wantOK  bool
	}{{
		pattern: "||example.com^",
		wantDom: "example.com",
		wantOK:  true,
	}, {
		pattern: "||sub_1.example-2.vn^",
		wantDom: "sub_1.example-2.vn",
		wantOK:  true,
	}, {
		pattern: "||example.com^$dnsrewrite=NXDOMAIN;;",
		wantOK:  false,
	}, {
		pattern: "||*.example.com^",
		wantOK:  false,
	}, {
		pattern: "|edge.example.com^",
		wantOK:  false,
	}, {
		pattern: "||example.com",
		wantOK:  false,
	}, {
		pattern: "||^",
		wantOK:  false,
	}, {
		pattern: "||.example.com^",
		wantOK:  false,
	}, {
		pattern: "||example..com^",
		wantOK:  false,
	}} {
		dom, ok := extractSimpleDomainPattern(tc.pattern)
		assert.Equal(t, tc.wantOK, ok, tc.pattern)
		if tc.wantOK {
			assert.Equal(t, tc.wantDom, dom, tc.pattern)
		}
	}
}

func TestBlockedServices_All71ServicesMatrix(t *testing.T) {
	ctx := testutil.ContextWithTimeout(t, testTimeout)
	InitModule(ctx, testLogger)

	d, _ := newForTest(t, nil, nil)
	t.Cleanup(d.Close)

	serviceMatrix := map[string][]string{
		"baomoi":               {"baomoi.com", "baomoi.com.vn", "api.baomoi.vn", "bmcdn.me"},
		"be":                   {"be.com.vn", "be.vn", "be.xyz", "begroup.vn", "begroup.com.vn"},
		"bigo_live":            {"bigo.tv", "bigo.live", "bigo.sg", "bigocdn.com", "bigolive.tv"},
		"bilibili":             {"bilibili.com", "api.bilibili.com", "b23.tv", "bilivideo.com", "upos-hz-mirrorakam.akamaized.net"},
		"chatgpt":              {"chatgpt.com", "chat.openai.com.cdn.cloudflare.net", "oaistatic.com", "oaiusercontent.com", "chat.com"},
		"claude":               {"claude.ai", "api.anthropic.com", "anthropic.com", "claude.com"},
		"cloudflare_warp":      {"api.cloudflareclient.com", "engage.cloudflareclient.com", "cloudflarewarp.com", "warp.plus"},
		"copilot":              {"copilot.microsoft.com", "copilot.cloud.microsoft", "copilot.bing.com", "sydney.bing.com"},
		"dantri":               {"dantri.com.vn", "dantri.com", "cdn.dantricdn.com"},
		"deepseek":             {"deepseek.com", "chat.deepseek.com", "api.deepseek.ai", "deepseeksvc.com"},
		"discord":              {"dis.gd", "discord-activities.com", "discordstatus.com", "airhorn.solutions"},
		"dot_kich":             {"cf.goplay.vn", "dotkich.goplay.vn", "cf.vtc.vn", "api-cftracking.goplay.vn"},
		"epic_games":           {"unrealengine.com", "fortnite.com", "eac-cdn.com", "easy.ac"},
		"expressvpn":           {"expressvpn.com", "expressapisv1.net", "expressapisv2.net", "expressapisv3.net", "xvpn.io"},
		"facebook":             {"facebook.com", "fbcdn.net", "fbsbx.com", "messenger.com", "meta.com"},
		"fpt_play":             {"fptplay.vn", "fptplay.com.vn", "fptplay.net", "api.fptplay.net.vn"},
		"free_fire":            {"ff.garena.com", "ff.garena.vn", "dlmobilegarena-a.akamaihd.net", "avatargarenanow-a.akamaihd.net"},
		"garena":               {"garena.co.id", "garena.co.th", "garenanow.net", "cdngarenanow-a.akamaihd.net"},
		"gemini":               {"bard.google.com", "aistudio.google.com", "ai.google.dev", "robinfrontend-pa.googleapis.com"},
		"ghn":                  {"ghn.vn", "ghn.com.vn", "api.giaohangnhanh.vn", "5ship.vn"},
		"ghtk":                 {"ghtk.vn", "giaohangtietkiem.vn", "services.giaohangtietkiem.vn", "ghtklab.com"},
		"grab":                 {"grab.com", "api.grab.com", "grabtaxi.com", "grabpay.com"},
		"hago":                 {"hago.tv", "ihago.net", "api.hago.sg", "hzmk.site"},
		"icloud_private_relay": {"mask.icloud.com", "mask-h2.icloud.com", "mask-canary.icloud.com", "mask.apple-dns.net", "doh.dns.apple.com"},
		"instagram":            {"instagram.com", "i.instagram.com", "bookstagram.com", "wwwinstagram.com"},
		"iqiyi":                {"iq.com", "iqiyi.com", "cache.video.iqiyi.com", "qy.net"},
		"kakaotalk":            {"kakao.com", "talk.kakao.com", "kakaocdn.net", "kakaocorp.com"},
		"kenh14":               {"kenh14.vn", "k14.vn", "kenh14cdn.com", "hot14.mediacdn.vn"},
		"lazada":               {"lazada.vn", "lazada.sg", "slatic.net", "laz-img-cdn.alicdn.com"},
		"leagueoflegends":      {"leagueoflegends.com", "lienminh.vnggames.com", "lmht.vnggames.com", "lol.riotgames.com"},
		"lien_quan":            {"aov.garena.vn", "arenaofvalor.com", "garena.com", "rov.in.th"},
		"line":                 {"line-apps.com", "obs.line-apps.com", "lin.ee", "gcld-line.com"},
		"linkedin":             {"linkedin.com", "www.linkedin.com", "bizographics.com", "lnkd.in"},
		"litmatch":             {"litmatch.net", "litmatchapp.com", "litatom.com", "ksztagent.com"},
		"microsoft_teams":      {"teams.cdn.office.net", "teams.cloud.microsoft", "lync.com", "trouter.io"},
		"minecraft":            {"minecraft.net", "session.minecraft.net", "mojang.com", "minecraft-services.net"},
		"netflix":              {"netflix.com", "api.netflix.com", "nflxvideo.net", "nflxso.net", "fast.com"},
		"nordvpn":              {"nordvpn.com", "api.nordvpn.com", "nordcdn.com", "nordaccount.com", "zwyr157wwiu6eior.com"},
		"pinterest":            {"pinterest.vn", "www.pinterest.vn", "pinimg.com", "pin.it"},
		"pops":                 {"pops.vn", "pops.asia", "popskids.tv", "popsww.com"},
		"proton":               {"proton.me", "vpn-api.proton.me", "protonmail.com", "getproton.me"},
		"pubg_mobile":          {"pubgmobile.com", "igamecj.com", "proximabeta.com", "pubgm.zing.vn", "kraftonde.com"},
		"reddit":               {"reddit.com", "redditmedia.com", "redd.it", "redditstatic.com"},
		"roblox":               {"roblox.com", "rbx.com", "rblx.co", "robloxlabs.com"},
		"shopee":               {"shopee.vn", "mall.shopee.vn", "shopeemobile.com", "susercontent.com"},
		"soundcloud":           {"soundcloud.com", "api.soundcloud.com", "sndcdn.com", "p-cdn.us"},
		"spotify":              {"spotify.com", "api.spotify.com", "spotifycdn.com", "scdn.co"},
		"steam":                {"s.team", "wmsjsteam.com", "playartifact.com", "dl.steam.ksyna.com"},
		"surfshark":            {"surfshark.com", "api.surfshark.com", "surfshark.app", "surfsharkstatus.com"},
		"telegram":             {"t.me", "cdn-telegram.org", "comments.app", "fragment.com"},
		"thanhnien":            {"thanhnien.vn", "thanhnien.com.vn", "thanhnien.mediacdn.vn"},
		"threads":              {"threads.net", "threads.com", "threads.c10r.facebook.com"},
		"tiki":                 {"tiki.vn", "api.tiki.vn", "tikicdn.com", "ti.ki"},
		"tiktok":               {"bytedance.com", "API.TikTokV.COM.", "ttwstatic.com", "zijieapi.com"},
		"tinder":               {"tinder.com", "gotinder.com", "tinder.co", "tindersparks.com"},
		"toc_chien":            {"wildrift.riotgames.com", "lolm.vnggames.com", "riotgames.com", "wildriftesports.com"},
		"truy_kich":            {"truykich.vn", "truykich.net", "truykich.vtcgame.vn", "truykich2.vn"},
		"tuoitre":              {"tuoitre.vn", "tuoitre.com.vn", "tuoitrenews.vn", "tto.vn"},
		"tv360":                {"tv360.vn", "tv360.com.vn", "tv360.viettel.vn"},
		"twitch":               {"twitch.a2z.com", "jtvnw.net", "ttvnw.net", "live-video.net"},
		"twitter":              {"x.com", "t.co", "cms-twdigitalassets.com", "ads-twitter.com"},
		"valorant":             {"playvalorant.com", "val.riotgames.com", "riotcdn.net", "rgpub.io", "vanguard.riotgames.com"},
		"viber":                {"viber.com", "vb.me", "vbcdn.net", "viberdns.com"},
		"vietnamnet":           {"vietnamnet.vn", "vietnamnet.com.vn", "vnn-res.vgcloud.vn", "vnn.vn"},
		"vnexpress":            {"vnexpress.net", "vnexpress.com.vn", "vnecdn.net", "s1.vnecdn.net"},
		"vtv_giai_tri":         {"vtvgiaitri.vn", "vtvgiaitri.com", "vtvdigital.org"},
		"vtv_go":               {"vtvgo.vn", "vtvgo.com.vn", "vtvdigital.org"},
		"wechat":               {"wechat.com", "weixin.qq.com", "mmbiz.qpic.cn", "servicewechat.com"},
		"whatsapp":             {"wa.me", "wa-cdn.net", "whatsapp.tv", "whatsappbrand.com"},
		"youtube":              {"youtube.com", "WWW.YouTube.COM.", "youtubei.googleapis.com", "googlevideo.com", "ytimg.com", "youtu.be", "youtube.com.vn"},
		"zalo":                 {"zalo.me", "chat.zdn.vn", "stc-chat.zdn.vn", "zaloapp.com", "zadn.vn", "zalopay.vn"},
	}

	require.Len(t, serviceMatrix, len(blockedServices), "every blocked service must be covered in test matrix")

	for _, s := range blockedServices {
		hosts, ok := serviceMatrix[s.ID]
		require.True(t, ok, "missing test matrix entry for service %q", s.ID)

		t.Run(s.ID, func(t *testing.T) {
			setts := &Settings{
				ProtectionEnabled: true,
				FilteringEnabled:  true,
			}
			d.ApplyBlockedServicesList(setts, []string{s.ID})

			for _, host := range hosts {
				res, err := d.CheckHost(host, dns.TypeA, setts)
				require.NoError(t, err)
				assert.True(t, res.IsFiltered, "svc=%s host=%s should be blocked", s.ID, host)
				assert.Equal(t, FilteredBlockedService, res.Reason, "svc=%s host=%s", s.ID, host)
				assert.Equal(t, s.ID, res.ServiceName, "svc=%s host=%s", s.ID, host)

				if s.ID == "icloud_private_relay" {
					require.NotNil(t, res.DNSRewriteResult, host)
					assert.Equal(t, dns.RcodeNameError, res.DNSRewriteResult.RCode, host)
				}
			}
		})
	}
}

func TestBlockedServices_AntiBypassAndCanaries(t *testing.T) {
	ctx := testutil.ContextWithTimeout(t, testTimeout)
	InitModule(ctx, testLogger)

	d, setts := newForTest(t, nil, nil)
	t.Cleanup(d.Close)

	// No blocked services enabled -> anti-bypass stays inactive.
	d.ApplyBlockedServicesList(setts, nil)
	for _, host := range []string{"dns.google", "mask-canary.icloud.com", "nordvpn.com", "urbanvpn.com"} {
		res, err := d.CheckHost(host, dns.TypeA, setts)
		require.NoError(t, err)
		assert.False(t, res.IsFiltered, host)
	}

	// Enabling a single blocked service activates anti-bypass rules.
	d.ApplyBlockedServicesList(setts, []string{"tiktok"})
	antiBypassHosts := []string{
		// Public DoH / DoT / DoQ
		"dns.google",
		"dns64.dns.google",
		"cloudflare-dns.com",
		"dns0.eu",
		"doh.dns.apple.com",
		"d.adguard-dns.com",
		"doh.umbrella.com",
		"basic.rethinkdns.com",
		// Apple / Mozilla / DDR canaries
		"mask-canary.icloud.com",
		"mask.apple-dns.net",
		"mask-api.fe2.apple-dns.net",
		"doh-dns-apple-com.v.aaplimg.com",
		"use-application-dns.net",
		"_dns.resolver.arpa",
		// VPN bypass endpoints
		"nordvpn.com",
		"zwyr157wwiu6eior.com",
		"expressapisv3.net",
		"surfshark.app",
		"vpn-api.proton.me",
		"urbanvpn.com",
		"hola.org",
		"browsec.com",
		"turbovpn.com",
	}
	for _, host := range antiBypassHosts {
		res, err := d.CheckHost(host, dns.TypeHTTPS, setts)
		require.NoError(t, err)
		assert.True(t, res.IsFiltered, "anti-bypass should block %s", host)
		assert.Equal(t, FilteredBlockedService, res.Reason, host)
		assert.Equal(t, AntiBypassServiceID, res.ServiceName, host)
	}

	// Canary host helper detection (case-insensitive and FQDN-safe).
	for _, host := range []string{
		"use-application-dns.net",
		"USE-APPLICATION-DNS.NET.",
		"mask.icloud.com",
		"mask-canary.icloud.com.",
		"mask.apple-dns.net",
		"mask-api.fe2.apple-dns.net",
		"canary.apple-dns.net",
		"doh.dns.apple.com",
		"doh-dns-apple-com.v.aaplimg.com",
		"_dns.resolver.arpa",
	} {
		assert.True(t, IsBypassCanaryHost(host), host)
	}
	for _, benign := range []string{"icloud.com", "apple.com", "google.com"} {
		assert.False(t, IsBypassCanaryHost(benign), benign)
	}
}

func TestBlockedServices_ZeroFalsePositives(t *testing.T) {
	ctx := testutil.ContextWithTimeout(t, testTimeout)
	InitModule(ctx, testLogger)

	d, setts := newForTest(t, nil, nil)
	t.Cleanup(d.Close)

	d.ApplyBlockedServicesList(setts, serviceIDs)

	benignHosts := []string{
		"google.com",
		"www.google.com",
		"dl.google.com",
		"gvt1.com",
		"gvt2.com",
		"apple.com",
		"icloud.com",
		"captive.apple.com",
		"microsoft.com",
		"windowsupdate.com",
		"github.com",
		"cloudflare.com",
		"tailscale.com",
		"zerotier.com",
		"vnpt.vn",
		"viettel.vn",
		"fpt.vn",
		"vtv.vn",
		"chinhphu.vn",
		"gov.vn",
		"vietcombank.com.vn",
		"momo.vn",
		"vnpay.vn",
		"wikipedia.org",
		"stackoverflow.com",
		"vng.com.vn",
		"zdn.vn",
		"mediacdn.vn",
		"auth0.com",
		"sentry.io",
		"alicdn.com",
	}
	for _, host := range benignHosts {
		res, err := d.CheckHost(host, dns.TypeA, setts)
		require.NoError(t, err)
		assert.False(t, res.IsFiltered, "benign host %s matched service %q (%v)", host, res.ServiceName, res.Rules)
	}
}

func TestBlockedServices_NilScheduleAndHTTPAPI(t *testing.T) {
	ctx := testutil.ContextWithTimeout(t, testTimeout)
	InitModule(ctx, testLogger)

	changedCount := 0
	d, err := New(&Config{
		Logger: testLogger,
		ConfModifier: &aghtest.ConfigModifier{
			OnApply: func(context.Context) {},
		},
		OnBlockedServicesChanged: func() {
			changedCount++
		},
		BlockedServices: &BlockedServices{
			IDs:      []string{"zalo"},
			Schedule: nil,
		},
	}, nil)
	require.NoError(t, err)
	t.Cleanup(d.Close)

	// Nil schedule must still apply global blocked services.
	setts := d.Settings()
	setts.ProtectionEnabled = true
	d.ApplyBlockedServices(setts)

	res, err := d.CheckHost("chat.zdn.vn", dns.TypeA, setts)
	require.NoError(t, err)
	assert.True(t, res.IsFiltered)
	assert.Equal(t, "zalo", res.ServiceName)

	// Nil BlockedServices / nil IDs must serialize "ids": [] (never null).
	d.confMu.Lock()
	d.conf.BlockedServices = &BlockedServices{IDs: nil, Schedule: nil}
	d.confMu.Unlock()

	getRec := httptest.NewRecorder()
	getReq := httptest.NewRequest(http.MethodGet, "/control/blocked_services/get", nil)
	d.handleBlockedServicesGet(getRec, getReq)
	require.Equal(t, http.StatusOK, getRec.Code)
	assert.NotContains(t, getRec.Body.String(), `"ids":null`)

	var gotBsvc struct {
		Schedule json.RawMessage `json:"schedule"`
		IDs      []string        `json:"ids"`
	}
	require.NoError(t, json.Unmarshal(getRec.Body.Bytes(), &gotBsvc))
	assert.NotNil(t, gotBsvc.IDs)
	assert.Empty(t, gotBsvc.IDs)
	assert.NotEmpty(t, gotBsvc.Schedule)
	assert.NotEqual(t, "null", string(gotBsvc.Schedule))

	listRec := httptest.NewRecorder()
	listReq := httptest.NewRequest(http.MethodGet, "/control/blocked_services/list", nil)
	d.handleBlockedServicesList(listRec, listReq)
	require.Equal(t, http.StatusOK, listRec.Code)
	assert.Equal(t, "[]\n", listRec.Body.String())

	// PUT /control/blocked_services/update triggers OnBlockedServicesChanged.
	updRec := httptest.NewRecorder()
	updReq := httptest.NewRequest(
		http.MethodPut,
		"/control/blocked_services/update",
		strings.NewReader(`{"ids":["zalo"],"schedule":{"time_zone":"UTC"}}`),
	)
	d.handleBlockedServicesUpdate(updRec, updReq)
	require.Equal(t, http.StatusOK, updRec.Code)
	assert.Equal(t, 1, changedCount)

	// POST /control/blocked_services/set triggers OnBlockedServicesChanged.
	setRec := httptest.NewRecorder()
	setReq := httptest.NewRequest(
		http.MethodPost,
		"/control/blocked_services/set",
		strings.NewReader(`["youtube"]`),
	)
	d.handleBlockedServicesSet(setRec, setReq)
	require.Equal(t, http.StatusOK, setRec.Code)
	assert.Equal(t, 2, changedCount)
	assert.Equal(t, []string{"youtube"}, d.conf.BlockedServices.IDs)
	assert.NotNil(t, d.conf.BlockedServices.Schedule)
}

func TestBlockedServices_IsKnownHost(t *testing.T) {
	ctx := testutil.ContextWithTimeout(t, testTimeout)
	InitModule(ctx, testLogger)

	for _, host := range []string{
		"youtube.com",
		"WWW.YouTube.COM.",
		"api.tiktokv.com",
		"chat.zdn.vn",
		"fbcdn-a.akamaihd.net",
		"mask.icloud.com",
		"mask-canary.icloud.com.",
		"dns.google",
		"nordvpn.com",
		"use-application-dns.net.",
	} {
		assert.True(t, IsKnownBlockedServiceHost(host), "expected known blocked-service host %q", host)
	}

	for _, host := range []string{
		"",
		".",
		"example.com",
		"google.com",
		"vnpt.vn",
		"evil-tiktok.com",
		"notzalo.me",
	} {
		assert.False(t, IsKnownBlockedServiceHost(host), "unexpected blocked-service host match %q", host)
	}
}

func TestBlockedServices_ApplyImported(t *testing.T) {
	ctx := testutil.ContextWithTimeout(t, testTimeout)
	InitModule(ctx, testLogger)

	changed := 0
	d, err := New(&Config{
		Logger:  testLogger,
		DataDir: t.TempDir(),
		OnBlockedServicesChanged: func() {
			changed++
		},
	}, nil)
	require.NoError(t, err)
	t.Cleanup(d.Close)

	d.ApplyImported(ctx, &Config{
		ProtectionEnabled: true,
		FilteringEnabled:  true,
		BlockingMode:      BlockingModeDefault,
		BlockedServices: &BlockedServices{
			IDs:      nil,
			Schedule: nil,
		},
	})

	assert.Equal(t, 1, changed)
	d.confMu.RLock()
	bsvc := d.conf.BlockedServices
	d.confMu.RUnlock()
	require.NotNil(t, bsvc)
	assert.NotNil(t, bsvc.IDs)
	assert.Empty(t, bsvc.IDs)
	assert.NotNil(t, bsvc.Schedule)
}

func BenchmarkSafeBrowsing(b *testing.B) {
	d, setts := newForTest(b, &Config{
		Logger:              testLogger,
		SafeBrowsingEnabled: true,
		SafeBrowsingChecker: newChecker(sbBlocked),
	}, nil)
	b.Cleanup(d.Close)

	var res Result
	var err error
	b.ReportAllocs()
	for b.Loop() {
		res, err = d.CheckHost(sbBlocked, dns.TypeA, setts)
	}

	require.NoError(b, err)
	assert.Truef(b, res.IsFiltered, "expected hostname %q to match", sbBlocked)

	// Most recent results:
	//
	//	goos: darwin
	//	goarch: arm64
	//	pkg: github.com/AdguardTeam/AdGuardHome/internal/filtering
	//	cpu: Apple M3
	//	BenchmarkSafeBrowsing-8   	  846363	      1280 ns/op	    1424 B/op	      41 allocs/op
}

func BenchmarkSafeBrowsing_parallel(b *testing.B) {
	d, setts := newForTest(b, &Config{
		Logger:              testLogger,
		SafeBrowsingEnabled: true,
		SafeBrowsingChecker: newChecker(sbBlocked),
	}, nil)
	b.Cleanup(d.Close)

	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			res, err := d.CheckHost(sbBlocked, dns.TypeA, setts)
			require.NoError(b, err)

			assert.Truef(b, res.IsFiltered, "expected hostname %q to match", sbBlocked)
		}
	})

	// Most recent results:
	//
	//	goos: darwin
	//	goarch: arm64
	//	pkg: github.com/AdguardTeam/AdGuardHome/internal/filtering
	//	cpu: Apple M3
	//	BenchmarkSafeBrowsing_parallel-8   	 1040792	      1076 ns/op	    1472 B/op	      43 allocs/op
}
