package dnsforward

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/AdguardTeam/AdGuardHome/internal/aghtest"
	"github.com/AdguardTeam/AdGuardHome/internal/filtering"
	"github.com/AdguardTeam/AdGuardHome/internal/schedule"
	"github.com/AdguardTeam/dnsproxy/proxy"
	"github.com/AdguardTeam/dnsproxy/upstream"
	"github.com/AdguardTeam/golibs/netutil"
	"github.com/AdguardTeam/golibs/testutil"
	"github.com/miekg/dns"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestServer_filterDNSResponse(t *testing.T) {
	const (
		passedIPv4Str  = "1.1.1.1"
		blockedIPv4Str = "1.2.3.4"
		blockedIPv6Str = "1234::cdef"
		blockRules     = blockedIPv4Str + "\n" + blockedIPv6Str + "\n"
	)

	var (
		passedIPv4  net.IP = netip.MustParseAddr(passedIPv4Str).AsSlice()
		blockedIPv4 net.IP = netip.MustParseAddr(blockedIPv4Str).AsSlice()
		blockedIPv6 net.IP = netip.MustParseAddr(blockedIPv6Str).AsSlice()
	)

	filters := []filtering.Filter{{
		ID: 0, Data: []byte(blockRules),
	}}

	f, err := filtering.New(&filtering.Config{
		Logger: testLogger,
	}, filters)
	require.NoError(t, err)

	f.SetEnabled(true)

	s, err := NewServer(DNSCreateParams{
		DHCPServer:        &testDHCP{},
		DNSFilter:         f,
		PrivateNets:       netutil.SubnetSetFunc(netutil.IsLocallyServed),
		Logger:            testLogger,
		TLSConfigProvider: testTLSConfigProvider,
	})
	require.NoError(t, err)

	testCases := []struct {
		req      *dns.Msg
		name     string
		wantRule string
		respAns  []dns.RR
	}{{
		name:     "pass",
		req:      createTestMessageWithType(aghtest.ReqFQDN, dns.TypeA),
		wantRule: "",
		respAns: []dns.RR{&dns.A{
			Hdr: dns.RR_Header{
				Name:   aghtest.ReqFQDN,
				Rrtype: dns.TypeA,
				Class:  dns.ClassINET,
			},
			A: passedIPv4,
		}},
	}, {
		name:     "ipv4",
		req:      createTestMessageWithType(aghtest.ReqFQDN, dns.TypeA),
		wantRule: blockedIPv4Str,
		respAns: []dns.RR{&dns.A{
			Hdr: dns.RR_Header{
				Name:   aghtest.ReqFQDN,
				Rrtype: dns.TypeA,
				Class:  dns.ClassINET,
			},
			A: blockedIPv4,
		}},
	}, {
		name:     "ipv6",
		req:      createTestMessageWithType(aghtest.ReqFQDN, dns.TypeAAAA),
		wantRule: blockedIPv6Str,
		respAns: []dns.RR{&dns.AAAA{
			Hdr: dns.RR_Header{
				Name:   aghtest.ReqFQDN,
				Rrtype: dns.TypeAAAA,
				Class:  dns.ClassINET,
			},
			AAAA: blockedIPv6,
		}},
	}, {
		name:     "ipv4hint",
		req:      createTestMessageWithType(aghtest.ReqFQDN, dns.TypeHTTPS),
		wantRule: blockedIPv4Str,
		respAns: newSVCBHintsAnswer(
			aghtest.ReqFQDN,
			[]dns.SVCBKeyValue{
				&dns.SVCBIPv4Hint{Hint: []net.IP{blockedIPv4}},
				&dns.SVCBIPv6Hint{Hint: []net.IP{}},
			},
		),
	}, {
		name:     "ipv6hint",
		req:      createTestMessageWithType(aghtest.ReqFQDN, dns.TypeHTTPS),
		wantRule: blockedIPv6Str,
		respAns: newSVCBHintsAnswer(
			aghtest.ReqFQDN,
			[]dns.SVCBKeyValue{
				&dns.SVCBIPv4Hint{Hint: []net.IP{}},
				&dns.SVCBIPv6Hint{Hint: []net.IP{blockedIPv6}},
			},
		),
	}, {
		name:     "ipv4_ipv6_hints",
		req:      createTestMessageWithType(aghtest.ReqFQDN, dns.TypeHTTPS),
		wantRule: blockedIPv4Str,
		respAns: newSVCBHintsAnswer(
			aghtest.ReqFQDN,
			[]dns.SVCBKeyValue{
				&dns.SVCBIPv4Hint{Hint: []net.IP{blockedIPv4}},
				&dns.SVCBIPv6Hint{Hint: []net.IP{blockedIPv6}},
			},
		),
	}, {
		name:     "pass_hints",
		req:      createTestMessageWithType(aghtest.ReqFQDN, dns.TypeHTTPS),
		wantRule: "",
		respAns: newSVCBHintsAnswer(
			aghtest.ReqFQDN,
			[]dns.SVCBKeyValue{
				&dns.SVCBIPv4Hint{Hint: []net.IP{passedIPv4}},
				&dns.SVCBIPv6Hint{Hint: []net.IP{}},
			},
		),
	}}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			resp := newResp(dns.RcodeSuccess, tc.req, tc.respAns)

			pctx := &proxy.DNSContext{
				Proto: proxy.ProtoUDP,
				Req:   tc.req,
				Res:   resp,
				Addr:  testClientAddrPort,
			}

			dctx := &dnsContext{
				proxyCtx: pctx,
				setts: &filtering.Settings{
					ProtectionEnabled: true,
					FilteringEnabled:  true,
				},
			}

			ctx := testutil.ContextWithTimeout(t, testTimeout)
			fltErr := s.filterDNSResponse(ctx, testLogger, dctx)
			require.NoError(t, fltErr)

			res := dctx.result
			if tc.wantRule == "" {
				assert.Nil(t, res)

				return
			}

			wantResult := &filtering.Result{
				IsFiltered: true,
				Reason:     filtering.FilteredBlockList,
				Rules: []*filtering.ResultRule{{
					Text: tc.wantRule,
				}},
			}

			assert.Equal(t, wantResult, res)
			assert.Equal(t, resp, dctx.origResp)
		})
	}
}

// newSVCBHintsAnswer returns a test HTTPS answer RRs with SVCB hints.
func newSVCBHintsAnswer(target string, hints []dns.SVCBKeyValue) (rrs []dns.RR) {
	return []dns.RR{&dns.HTTPS{
		SVCB: dns.SVCB{
			Hdr: dns.RR_Header{
				Name:   target,
				Rrtype: dns.TypeHTTPS,
				Class:  dns.ClassINET,
			},
			Target: target,
			Value:  hints,
		},
	}}
}

func TestServer_BlockedServicesCanaryNXDOMAIN(t *testing.T) {
	f, err := filtering.New(&filtering.Config{
		Logger:       testLogger,
		BlockingMode: filtering.BlockingModeDefault,
	}, nil)
	require.NoError(t, err)
	f.SetEnabled(true)

	s, err := NewServer(DNSCreateParams{
		DHCPServer:        &testDHCP{},
		DNSFilter:         f,
		PrivateNets:       netutil.SubnetSetFunc(netutil.IsLocallyServed),
		Logger:            testLogger,
		TLSConfigProvider: testTLSConfigProvider,
	})
	require.NoError(t, err)

	ctx := testutil.ContextWithTimeout(t, testTimeout)
	for _, canary := range []string{
		"use-application-dns.net.",
		"mask.icloud.com.",
		"mask-h2.icloud.com.",
		"_dns.resolver.arpa.",
	} {
		req := (&dns.Msg{}).SetQuestion(canary, dns.TypeA)
		pctx := &proxy.DNSContext{Req: req}
		resp := s.genDNSFilterMessage(ctx, testLogger, pctx, &filtering.Result{
			IsFiltered:  true,
			Reason:      filtering.FilteredBlockedService,
			ServiceName: filtering.AntiBypassServiceID,
		})
		assert.Equal(t, dns.RcodeNameError, resp.Rcode, canary)
	}

	req := (&dns.Msg{}).SetQuestion("youtube.com.", dns.TypeA)
	pctx := &proxy.DNSContext{Req: req}
	resp := s.genDNSFilterMessage(ctx, testLogger, pctx, &filtering.Result{
		IsFiltered:  true,
		Reason:      filtering.FilteredBlockedService,
		ServiceName: "youtube",
	})
	assert.Equal(t, dns.RcodeSuccess, resp.Rcode)
}

func TestServer_filterDNSResponse_ExtendedRecords(t *testing.T) {
	ctx := testutil.ContextWithTimeout(t, testTimeout)
	filtering.InitModule(ctx, testLogger)

	const blockedIPStr = "9.9.9.9"
	blockedIP := netip.MustParseAddr(blockedIPStr).AsSlice()
	blockedIPv6 := netip.MustParseAddr("2001:db8::99").AsSlice()

	f, err := filtering.New(&filtering.Config{
		Logger: testLogger,
	}, []filtering.Filter{{
		ID:   0,
		Data: []byte(blockedIPStr + "\n2001:db8::99\n"),
	}})
	require.NoError(t, err)
	f.SetEnabled(true)

	s, err := NewServer(DNSCreateParams{
		DHCPServer:        &testDHCP{},
		DNSFilter:         f,
		PrivateNets:       netutil.SubnetSetFunc(netutil.IsLocallyServed),
		Logger:            testLogger,
		TLSConfigProvider: testTLSConfigProvider,
	})
	require.NoError(t, err)

	makeSettings := func() (setts *filtering.Settings) {
		setts = f.Settings()
		setts.ProtectionEnabled = true
		setts.FilteringEnabled = true
		f.ApplyBlockedServicesList(setts, []string{"tiktok", "zalo"})

		return setts
	}

	testCases := []struct {
		name         string
		qtype        uint16
		aaaaDisabled bool
		ans          []dns.RR
		extra        []dns.RR
		wantFiltered bool
		wantReason   filtering.Reason
		wantService  string
	}{{
		name:  "https_target_blocked_service",
		qtype: dns.TypeHTTPS,
		ans: []dns.RR{&dns.HTTPS{
			SVCB: dns.SVCB{
				Hdr: dns.RR_Header{
					Name:   aghtest.ReqFQDN,
					Rrtype: dns.TypeHTTPS,
					Class:  dns.ClassINET,
				},
				Target: "v16.tiktokcdn.com.",
			},
		}},
		wantFiltered: true,
		wantReason:   filtering.FilteredBlockedService,
		wantService:  "tiktok",
	}, {
		name:  "svcb_target_blocked_service",
		qtype: dns.TypeSVCB,
		ans: []dns.RR{&dns.SVCB{
			Hdr: dns.RR_Header{
				Name:   aghtest.ReqFQDN,
				Rrtype: dns.TypeSVCB,
				Class:  dns.ClassINET,
			},
			Target: "api.tiktokv.com.",
		}},
		wantFiltered: true,
		wantReason:   filtering.FilteredBlockedService,
		wantService:  "tiktok",
	}, {
		name:  "svcb_ipv4_hint_blocked",
		qtype: dns.TypeSVCB,
		ans: []dns.RR{&dns.SVCB{
			Hdr: dns.RR_Header{
				Name:   aghtest.ReqFQDN,
				Rrtype: dns.TypeSVCB,
				Class:  dns.ClassINET,
			},
			Target: "clean.example.",
			Value: []dns.SVCBKeyValue{
				&dns.SVCBIPv4Hint{Hint: []net.IP{blockedIP}},
			},
		}},
		wantFiltered: true,
		wantReason:   filtering.FilteredBlockList,
	}, {
		name:         "svcb_ipv6_hint_stripped_when_aaaa_disabled",
		qtype:        dns.TypeSVCB,
		aaaaDisabled: true,
		ans: []dns.RR{&dns.SVCB{
			Hdr: dns.RR_Header{
				Name:   aghtest.ReqFQDN,
				Rrtype: dns.TypeSVCB,
				Class:  dns.ClassINET,
			},
			Target: "clean.example.",
			Value: []dns.SVCBKeyValue{
				&dns.SVCBIPv6Hint{Hint: []net.IP{blockedIPv6}},
			},
		}},
		wantFiltered: false,
	}, {
		name:  "srv_target_blocked_service",
		qtype: dns.TypeSRV,
		ans: []dns.RR{&dns.SRV{
			Hdr: dns.RR_Header{
				Name:   "_xmpp._tcp.example.",
				Rrtype: dns.TypeSRV,
				Class:  dns.ClassINET,
			},
			Target: "chat.zdn.vn.",
		}},
		wantFiltered: true,
		wantReason:   filtering.FilteredBlockedService,
		wantService:  "zalo",
	}, {
		name:  "extra_section_glue_blocked_service",
		qtype: dns.TypeA,
		ans: []dns.RR{&dns.A{
			Hdr: dns.RR_Header{
				Name:   aghtest.ReqFQDN,
				Rrtype: dns.TypeA,
				Class:  dns.ClassINET,
			},
			A: netip.MustParseAddr("1.1.1.1").AsSlice(),
		}},
		extra: []dns.RR{&dns.CNAME{
			Hdr: dns.RR_Header{
				Name:   "glue.example.",
				Rrtype: dns.TypeCNAME,
				Class:  dns.ClassINET,
			},
			Target: "v16.tiktokcdn.com.",
		}},
		wantFiltered: true,
		wantReason:   filtering.FilteredBlockedService,
		wantService:  "tiktok",
	}}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			s.conf.AAAADisabled = tc.aaaaDisabled
			req := createTestMessageWithType(aghtest.ReqFQDN, tc.qtype)
			resp := newResp(dns.RcodeSuccess, req, tc.ans)
			resp.Extra = tc.extra

			dctx := &dnsContext{
				proxyCtx: &proxy.DNSContext{
					Proto: proxy.ProtoUDP,
					Req:   req,
					Res:   resp,
					Addr:  testClientAddrPort,
				},
				setts: makeSettings(),
			}

			require.NoError(t, s.filterDNSResponse(ctx, testLogger, dctx))

			if !tc.wantFiltered {
				assert.Nil(t, dctx.result)
				if svcb, ok := dctx.proxyCtx.Res.Answer[0].(*dns.SVCB); ok && tc.aaaaDisabled {
					assert.Empty(t, svcb.Value)
				}

				return
			}

			require.NotNil(t, dctx.result)
			assert.True(t, dctx.result.IsFiltered)
			assert.Equal(t, tc.wantReason, dctx.result.Reason)
			if tc.wantService != "" {
				assert.Equal(t, tc.wantService, dctx.result.ServiceName)
			}
		})
	}
}

func TestServer_AllowlistCNAMECloakingHardLock(t *testing.T) {
	ctx := testutil.ContextWithTimeout(t, testTimeout)
	filtering.InitModule(ctx, testLogger)

	f, err := filtering.New(&filtering.Config{
		Logger:            testLogger,
		ProtectionEnabled: true,
		BlockingMode:      filtering.BlockingModeDefault,
		BlockedServices: &filtering.BlockedServices{
			IDs:      []string{"tiktok"},
			Schedule: schedule.EmptyWeekly(),
		},
		ApplyClientFiltering: applyEmptyClientFiltering,
	}, []filtering.Filter{{
		ID:   0,
		Data: []byte("@@||allowed.example^\n"),
	}})
	require.NoError(t, err)
	f.SetEnabled(true)

	dhcp := &testDHCP{
		OnEnabled:  func() (ok bool) { return false },
		OnHostByIP: func(ip netip.Addr) (host string) { return "" },
		OnIPByHost: func(host string) (_ netip.Addr) { panic(testutil.UnexpectedCall(host)) },
	}
	s, err := NewServer(DNSCreateParams{
		DHCPServer:        dhcp,
		DNSFilter:         f,
		PrivateNets:       netutil.SubnetSetFunc(netutil.IsLocallyServed),
		Logger:            testLogger,
		TLSConfigProvider: testTLSConfigProvider,
	})
	require.NoError(t, err)

	err = s.Prepare(ctx, &ServerConfig{
		UDPListenAddrs: []*net.UDPAddr{{}},
		TCPListenAddrs: []*net.TCPAddr{{}},
		TLSConf:        &TLSConfig{},
		Config: Config{
			UpstreamMode:     UpstreamModeLoadBalance,
			EDNSClientSubnet: &EDNSClientSubnet{Enabled: false},
			ClientsContainer: EmptyClientsContainer{},
		},
		ServePlainDNS: true,
	})
	require.NoError(t, err)

	cloakedIP := netip.MustParseAddr("203.0.113.55").AsSlice()
	s.conf.UpstreamConfig.Upstreams = []upstream.Upstream{&aghtest.UpstreamMock{
		OnAddress: func() string { return "mock.upstream.example" },
		OnExchange: func(_ context.Context, req *dns.Msg) (*dns.Msg, error) {
			resp := (&dns.Msg{}).SetRcode(req, dns.RcodeSuccess)
			resp.RecursionAvailable = true
			resp.Answer = []dns.RR{
				&dns.CNAME{
					Hdr: dns.RR_Header{
						Name:   "allowed.example.",
						Rrtype: dns.TypeCNAME,
						Class:  dns.ClassINET,
						Ttl:    60,
					},
					Target: "v16.tiktokcdn.com.",
				},
				&dns.A{
					Hdr: dns.RR_Header{
						Name:   "v16.tiktokcdn.com.",
						Rrtype: dns.TypeA,
						Class:  dns.ClassINET,
						Ttl:    60,
					},
					A: cloakedIP,
				},
			}

			return resp, nil
		},
		OnClose: func() error { return nil },
	}}

	// Verify response stage blocks CNAME cloaking even on NotFilteredAllowList.
	req := createTestMessage("allowed.example.")
	setts := s.dnsFilter.Settings()
	setts.ProtectionEnabled = true
	s.dnsFilter.ApplyAdditionalFiltering(testClientAddrPort.Addr(), "", setts)

	res, err := s.dnsFilter.CheckHost("allowed.example", dns.TypeA, setts)
	require.NoError(t, err)
	assert.Equal(t, filtering.NotFilteredAllowList, res.Reason)

	dctx := &dnsContext{
		proxyCtx: &proxy.DNSContext{
			Proto: proxy.ProtoUDP,
			Req:   req,
			Res: newResp(dns.RcodeSuccess, req, []dns.RR{
				&dns.CNAME{
					Hdr:    dns.RR_Header{Name: "allowed.example.", Rrtype: dns.TypeCNAME, Class: dns.ClassINET},
					Target: "v16.tiktokcdn.com.",
				},
				&dns.A{
					Hdr: dns.RR_Header{Name: "v16.tiktokcdn.com.", Rrtype: dns.TypeA, Class: dns.ClassINET},
					A:   cloakedIP,
				},
			}),
			Addr: testClientAddrPort,
		},
		setts:                setts,
		result:               &res,
		protectionEnabled:    true,
		responseFromUpstream: true,
	}
	rc := s.processFilteringAfterResponse(ctx, testLogger, dctx)
	assert.Equal(t, resultCodeSuccess, rc)
	require.NotNil(t, dctx.result)
	assert.True(t, dctx.result.IsFiltered)
	assert.Equal(t, filtering.FilteredBlockedService, dctx.result.Reason)
	assert.Equal(t, "tiktok", dctx.result.ServiceName)

	// Verify live server resolution over UDP also enforces the Hard-Lock.
	startDeferStop(t, s)
	addr := s.dnsProxy.Addr(proxy.ProtoUDP)
	dnsCli := dns.Client{}
	reply, _, err := dnsCli.Exchange(createTestMessage("allowed.example."), addr.String())
	require.NoError(t, err)
	assertResponse(t, reply, netip.IPv4Unspecified())
}

func TestServer_BlockedServicesCanaryAndModes(t *testing.T) {
	ctx := testutil.ContextWithTimeout(t, testTimeout)
	filtering.InitModule(ctx, testLogger)

	newTestSrv := func(mode filtering.BlockingMode) *Server {
		f, err := filtering.New(&filtering.Config{
			Logger:       testLogger,
			BlockingMode: mode,
			BlockingIPv4: netip.MustParseAddr("192.0.2.1"),
			BlockingIPv6: netip.MustParseAddr("2001:db8::1"),
		}, nil)
		require.NoError(t, err)
		f.SetEnabled(true)

		s, err := NewServer(DNSCreateParams{
			DHCPServer: &testDHCP{
				OnEnabled: func() bool { return false },
			},
			DNSFilter:         f,
			PrivateNets:       netutil.SubnetSetFunc(netutil.IsLocallyServed),
			Logger:            testLogger,
			TLSConfigProvider: testTLSConfigProvider,
		})
		require.NoError(t, err)
		s.addrProc = &aghtest.AddressProcessor{
			OnProcess: func(context.Context, netip.Addr) {},
			OnClose:   func() error { return nil },
		}

		return s
	}

	// Apple, Mozilla, and DDR canaries return NXDOMAIN even in Default mode.
	defaultSrv := newTestSrv(filtering.BlockingModeDefault)
	for _, canary := range []string{
		"use-application-dns.net.",
		"mask.icloud.com.",
		"mask-h2.icloud.com.",
		"mask-canary.icloud.com.",
		"mask-canary.v.aaplimg.com.",
		"mask.apple-dns.net.",
		"mask-api.fe2.apple-dns.net.",
		"doh.dns.apple.com.",
		"doh-dns-apple-com.v.aaplimg.com.",
		"_dns.resolver.arpa.",
	} {
		req := createTestMessageWithType(canary, dns.TypeHTTPS)
		resp := defaultSrv.genDNSFilterMessage(ctx, testLogger, &proxy.DNSContext{Req: req}, &filtering.Result{
			IsFiltered:  true,
			Reason:      filtering.FilteredBlockedService,
			ServiceName: filtering.AntiBypassServiceID,
		})
		assert.Equal(t, dns.RcodeNameError, resp.Rcode, canary)
	}

	// Non-canary hostname with DNSRewriteResult NXDOMAIN also returns NXDOMAIN.
	rewriteResp := defaultSrv.genDNSFilterMessage(
		ctx,
		testLogger,
		&proxy.DNSContext{Req: createTestMessageWithType("custom-relay.example.", dns.TypeA)},
		&filtering.Result{
			IsFiltered:       true,
			Reason:           filtering.FilteredBlockedService,
			ServiceName:      "icloud_private_relay",
			DNSRewriteResult: &filtering.DNSRewriteResult{RCode: dns.RcodeNameError},
		},
	)
	assert.Equal(t, dns.RcodeNameError, rewriteResp.Rcode)

	// Mixed-case Mozilla canary returns NXDOMAIN for A, AAAA, HTTPS, and SVCB.
	for _, qt := range []uint16{dns.TypeA, dns.TypeAAAA, dns.TypeHTTPS, dns.TypeSVCB} {
		pctx := &proxy.DNSContext{
			Req:  createTestMessageWithType("UsE-ApPlIcAtIoN-DnS.NeT.", qt),
			Addr: testClientAddrPort,
		}
		rc := defaultSrv.processInitial(ctx, testLogger, &dnsContext{proxyCtx: pctx})
		assert.Equal(t, resultCodeFinish, rc, "qtype=%d", qt)
		require.NotNil(t, pctx.Res, "qtype=%d", qt)
		assert.Equal(t, dns.RcodeNameError, pctx.Res.Rcode, "qtype=%d", qt)
	}

	// BlockingModeNXDOMAIN and BlockingModeREFUSED work across non-A qtypes.
	nxSrv := newTestSrv(filtering.BlockingModeNXDOMAIN)
	refusedSrv := newTestSrv(filtering.BlockingModeREFUSED)
	for _, qt := range []uint16{dns.TypeSVCB, dns.TypeSRV, dns.TypeTXT, dns.TypeMX} {
		req := createTestMessageWithType("example.com.", qt)
		res := &filtering.Result{IsFiltered: true, Reason: filtering.FilteredBlockList}

		nxResp := nxSrv.genDNSFilterMessage(ctx, testLogger, &proxy.DNSContext{Req: req}, res)
		assert.Equal(t, dns.RcodeNameError, nxResp.Rcode, "nxdomain qtype=%d", qt)

		refResp := refusedSrv.genDNSFilterMessage(ctx, testLogger, &proxy.DNSContext{Req: req}, res)
		assert.Equal(t, dns.RcodeRefused, refResp.Rcode, "refused qtype=%d", qt)
	}

	// TypeHTTPS under NullIP and CustomIP returns clean NODATA (with SOA).
	for _, mode := range []filtering.BlockingMode{filtering.BlockingModeNullIP, filtering.BlockingModeCustomIP} {
		srv := newTestSrv(mode)
		req := createTestMessageWithType("youtube.com.", dns.TypeHTTPS)
		resp := srv.genDNSFilterMessage(ctx, testLogger, &proxy.DNSContext{Req: req}, &filtering.Result{
			IsFiltered:  true,
			Reason:      filtering.FilteredBlockedService,
			ServiceName: "youtube",
		})
		assert.Equal(t, dns.RcodeSuccess, resp.Rcode, "mode=%v", mode)
		assert.Empty(t, resp.Answer, "mode=%v", mode)
		require.Len(t, resp.Ns, 1, "mode=%v", mode)
		assert.IsType(t, &dns.SOA{}, resp.Ns[0], "mode=%v", mode)
	}
}

func TestServer_BlockedServicesE2E_CacheFlush(t *testing.T) {
	ctx := testutil.ContextWithTimeout(t, testTimeout)
	filtering.InitModule(ctx, testLogger)

	routes := make(map[string]http.HandlerFunc)
	var srv *Server

	f, err := filtering.New(&filtering.Config{
		Logger:            testLogger,
		ProtectionEnabled: true,
		BlockingMode:      filtering.BlockingModeDefault,
		HTTPReg: &aghtest.Registrar{
			OnRegister: func(method, path string, h http.HandlerFunc) {
				routes[method+" "+path] = h
			},
		},
		ConfModifier: &aghtest.ConfigModifier{
			OnApply: func(context.Context) {},
		},
		OnBlockedServicesChanged: func() {
			if srv != nil {
				srv.ClearCache()
			}
		},
		BlockedServices:      emptyFilteringBlockedServices(),
		ApplyClientFiltering: applyEmptyClientFiltering,
	}, nil)
	require.NoError(t, err)
	f.SetEnabled(true)
	f.RegisterFilteringHandlers()

	updHandler, ok := routes[http.MethodPut+" /control/blocked_services/update"]
	require.True(t, ok, "missing PUT /control/blocked_services/update handler")

	dhcp := &testDHCP{
		OnEnabled:  func() (ok bool) { return false },
		OnHostByIP: func(ip netip.Addr) (host string) { return "" },
		OnIPByHost: func(host string) (_ netip.Addr) { panic(testutil.UnexpectedCall(host)) },
	}
	srv, err = NewServer(DNSCreateParams{
		DHCPServer:        dhcp,
		DNSFilter:         f,
		PrivateNets:       netutil.SubnetSetFunc(netutil.IsLocallyServed),
		Logger:            testLogger,
		TLSConfigProvider: testTLSConfigProvider,
	})
	require.NoError(t, err)

	err = srv.Prepare(ctx, &ServerConfig{
		UDPListenAddrs: []*net.UDPAddr{{}},
		TCPListenAddrs: []*net.TCPAddr{{}},
		TLSConf:        &TLSConfig{},
		Config: Config{
			UpstreamMode:     UpstreamModeLoadBalance,
			EDNSClientSubnet: &EDNSClientSubnet{Enabled: false},
			ClientsContainer: EmptyClientsContainer{},
			CacheEnabled:     true,
			CacheSize:        4096,
		},
		ServePlainDNS: true,
	})
	require.NoError(t, err)

	var upstreamCalls atomic.Int32
	srv.conf.UpstreamConfig.Upstreams = []upstream.Upstream{&aghtest.UpstreamMock{
		OnAddress: func() string { return "mock.tiktok.upstream" },
		OnExchange: func(_ context.Context, req *dns.Msg) (*dns.Msg, error) {
			upstreamCalls.Add(1)
			if resp := aghtest.MatchedResponse(req, dns.TypeA, "api.tiktokv.com.", "203.0.113.10"); resp != nil {
				return resp, nil
			}

			return new(dns.Msg).SetRcode(req, dns.RcodeNameError), nil
		},
		OnClose: func() error { return nil },
	}}

	startDeferStop(t, srv)
	addr := srv.dnsProxy.Addr(proxy.ProtoUDP).String()
	dnsCli := dns.Client{}

	// 1. Initially allowed and cached (with TTL clamped from 60s to 30s).
	reply, _, err := dnsCli.Exchange(createTestMessage("api.tiktokv.com."), addr)
	require.NoError(t, err)
	assertResponse(t, reply, netip.MustParseAddr("203.0.113.10"))
	assert.Equal(t, uint32(30), reply.Answer[0].Header().Ttl)

	reply, _, err = dnsCli.Exchange(createTestMessage("api.tiktokv.com."), addr)
	require.NoError(t, err)
	assertResponse(t, reply, netip.MustParseAddr("203.0.113.10"))
	assert.Equal(t, int32(1), upstreamCalls.Load(), "second query should hit DNS cache")

	// 2. Enable blocking for tiktok via HTTP API -> cache flushes -> immediate block.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(
		http.MethodPut,
		"/control/blocked_services/update",
		strings.NewReader(`{"ids":["tiktok"],"schedule":{"time_zone":"UTC"}}`),
	)
	updHandler(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	reply, _, err = dnsCli.Exchange(createTestMessage("api.tiktokv.com."), addr)
	require.NoError(t, err)
	assertResponse(t, reply, netip.IPv4Unspecified())

	// 3. Disable blocking via HTTP API -> cache flushes -> immediately unblocked.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(
		http.MethodPut,
		"/control/blocked_services/update",
		strings.NewReader(`{"ids":[],"schedule":{"time_zone":"UTC"}}`),
	)
	updHandler(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	reply, _, err = dnsCli.Exchange(createTestMessage("api.tiktokv.com."), addr)
	require.NoError(t, err)
	assertResponse(t, reply, netip.MustParseAddr("203.0.113.10"))
	assert.Equal(t, uint32(30), reply.Answer[0].Header().Ttl)
}

func TestServer_BlockedServiceResponseTTLClamping(t *testing.T) {
	ctx := testutil.ContextWithTimeout(t, testTimeout)
	filtering.InitModule(ctx, testLogger)

	f, err := filtering.New(&filtering.Config{
		Logger:            testLogger,
		ProtectionEnabled: true,
		BlockingMode:      filtering.BlockingModeDefault,
	}, nil)
	require.NoError(t, err)
	f.SetEnabled(true)

	s, err := NewServer(DNSCreateParams{
		DHCPServer:        &testDHCP{},
		DNSFilter:         f,
		PrivateNets:       netutil.SubnetSetFunc(netutil.IsLocallyServed),
		Logger:            testLogger,
		TLSConfigProvider: testTLSConfigProvider,
	})
	require.NoError(t, err)

	makeOPT := func() *dns.OPT {
		opt := &dns.OPT{
			Hdr: dns.RR_Header{Name: ".", Rrtype: dns.TypeOPT},
		}
		opt.SetUDPSize(4096)
		opt.SetDo(true)

		return opt
	}

	t.Run("clamp_service_domain_and_preserve_opt", func(t *testing.T) {
		opt := makeOPT()
		origOPTTTL := opt.Hdr.Ttl

		req := createTestMessage("youtube.com.")
		resp := newResp(dns.RcodeSuccess, req, []dns.RR{&dns.A{
			Hdr: dns.RR_Header{
				Name:   "youtube.com.",
				Rrtype: dns.TypeA,
				Class:  dns.ClassINET,
				Ttl:    3600,
			},
			A: netip.MustParseAddr("142.250.1.1").AsSlice(),
		}})
		resp.Ns = []dns.RR{&dns.SOA{
			Hdr: dns.RR_Header{
				Name:   "youtube.com.",
				Rrtype: dns.TypeSOA,
				Class:  dns.ClassINET,
				Ttl:    3600,
			},
			Minttl: 900,
		}}
		resp.Extra = []dns.RR{opt}

		dctx := &dnsContext{
			proxyCtx: &proxy.DNSContext{
				Req: req,
				Res: resp,
			},
			result:               &filtering.Result{},
			protectionEnabled:    true,
			responseFromUpstream: true,
		}

		s.clampBlockedServiceResponseTTL(dctx)
		assert.Equal(t, uint32(30), dctx.proxyCtx.Res.Answer[0].Header().Ttl)
		soa := dctx.proxyCtx.Res.Ns[0].(*dns.SOA)
		assert.Equal(t, uint32(30), soa.Hdr.Ttl)
		assert.Equal(t, uint32(30), soa.Minttl)
		gotOPT := dctx.proxyCtx.Res.Extra[0].(*dns.OPT)
		assert.Equal(t, origOPTTTL, gotOPT.Hdr.Ttl)
	})

	t.Run("keep_already_low_ttl", func(t *testing.T) {
		req := createTestMessage("youtube.com.")
		resp := newResp(dns.RcodeSuccess, req, []dns.RR{&dns.A{
			Hdr: dns.RR_Header{
				Name:   "youtube.com.",
				Rrtype: dns.TypeA,
				Class:  dns.ClassINET,
				Ttl:    10,
			},
			A: netip.MustParseAddr("142.250.1.1").AsSlice(),
		}})

		dctx := &dnsContext{
			proxyCtx: &proxy.DNSContext{
				Req: req,
				Res: resp,
			},
			result:               &filtering.Result{},
			protectionEnabled:    true,
			responseFromUpstream: true,
		}

		s.clampBlockedServiceResponseTTL(dctx)
		assert.Same(t, resp, dctx.proxyCtx.Res)
		assert.Equal(t, uint32(10), dctx.proxyCtx.Res.Answer[0].Header().Ttl)
	})

	t.Run("clamp_cname_to_service_domain", func(t *testing.T) {
		req := createTestMessage("alias.example.")
		resp := newResp(dns.RcodeSuccess, req, []dns.RR{
			&dns.CNAME{
				Hdr: dns.RR_Header{
					Name:   "alias.example.",
					Rrtype: dns.TypeCNAME,
					Class:  dns.ClassINET,
					Ttl:    600,
				},
				Target: "v16.tiktokcdn.com.",
			},
			&dns.A{
				Hdr: dns.RR_Header{
					Name:   "v16.tiktokcdn.com.",
					Rrtype: dns.TypeA,
					Class:  dns.ClassINET,
					Ttl:    600,
				},
				A: netip.MustParseAddr("203.0.113.20").AsSlice(),
			},
		})

		dctx := &dnsContext{
			proxyCtx: &proxy.DNSContext{
				Req: req,
				Res: resp,
			},
			result:               &filtering.Result{},
			protectionEnabled:    true,
			responseFromUpstream: true,
		}

		s.clampBlockedServiceResponseTTL(dctx)
		assert.Equal(t, uint32(30), dctx.proxyCtx.Res.Answer[0].Header().Ttl)
		assert.Equal(t, uint32(30), dctx.proxyCtx.Res.Answer[1].Header().Ttl)
	})

	t.Run("leave_non_service_domain_ttl_unchanged", func(t *testing.T) {
		req := createTestMessage("example.com.")
		resp := newResp(dns.RcodeSuccess, req, []dns.RR{&dns.A{
			Hdr: dns.RR_Header{
				Name:   "example.com.",
				Rrtype: dns.TypeA,
				Class:  dns.ClassINET,
				Ttl:    3600,
			},
			A: netip.MustParseAddr("93.184.216.34").AsSlice(),
		}})

		dctx := &dnsContext{
			proxyCtx: &proxy.DNSContext{
				Req: req,
				Res: resp,
			},
			result:               &filtering.Result{},
			protectionEnabled:    true,
			responseFromUpstream: true,
		}

		s.clampBlockedServiceResponseTTL(dctx)
		assert.Same(t, resp, dctx.proxyCtx.Res)
		assert.Equal(t, uint32(3600), dctx.proxyCtx.Res.Answer[0].Header().Ttl)
	})
}
