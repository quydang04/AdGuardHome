package dnsforward

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strings"

	"github.com/AdguardTeam/AdGuardHome/internal/filtering"
	"github.com/AdguardTeam/urlfilter/rules"
	"github.com/miekg/dns"
)

// clientRequestFilteringSettings looks up client filtering settings using the
// client's IP address and ID, if any, from dctx.
func (s *Server) clientRequestFilteringSettings(dctx *dnsContext) (setts *filtering.Settings) {
	setts = s.dnsFilter.Settings()
	setts.ProtectionEnabled = dctx.protectionEnabled
	s.dnsFilter.ApplyAdditionalFiltering(dctx.proxyCtx.Addr.Addr(), dctx.clientID, setts)

	return setts
}

// filterDNSRequest applies the dnsFilter and sets dctx.proxyCtx.Res if the
// request was filtered.  l and dctx must not be nil.
func (s *Server) filterDNSRequest(
	ctx context.Context,
	l *slog.Logger,
	dctx *dnsContext,
) (res *filtering.Result, err error) {
	pctx := dctx.proxyCtx
	req := pctx.Req
	q := req.Question[0]
	host := strings.TrimSuffix(q.Name, ".")

	resVal, err := s.dnsFilter.CheckHost(host, q.Qtype, dctx.setts)
	if err != nil {
		return nil, fmt.Errorf("checking host %q: %w", host, err)
	}

	// TODO(a.garipov): Make CheckHost return a pointer.
	res = &resVal

	checkReason := true
	if isRewrittenCNAME(res) {
		// Resolve the new canonical name, not the original host name.  The
		// original question is readded in processFilteringAfterResponse.
		dctx.origQuestion = q
		req.Question[0].Name = dns.Fqdn(res.CanonName)
		checkReason = false
	} else if res.IsFiltered {
		l.DebugContext(ctx, "host is filtered", "reason", res.Reason)
		pctx.Res = s.genDNSFilterMessage(ctx, l, pctx, res)
		checkReason = false
	}

	if !checkReason {
		return res, err
	}

	switch res.Reason {
	case
		filtering.FilteredSafeSearch,
		filtering.Rewritten:
		pctx.Res = s.getCNAMEWithIPs(ctx, req, res.IPList, res.CanonName)
	case
		filtering.RewrittenAutoHosts,
		filtering.RewrittenRule:
		if err = s.filterDNSRewrite(ctx, req, res, pctx); err != nil {
			return nil, err
		}
	}

	return res, err
}

// isRewrittenCNAME returns true if the request considered to be rewritten with
// CNAME and has no resolved IPs.
func isRewrittenCNAME(res *filtering.Result) (ok bool) {
	switch res.Reason {
	case
		filtering.FilteredSafeSearch,
		filtering.Rewritten,
		filtering.RewrittenRule:
		return res.CanonName != "" && len(res.IPList) == 0
	default:
		return false
	}
}

// checkHostRules checks the host against filters.  It is safe for concurrent
// use.
func (s *Server) checkHostRules(
	host string,
	rrtype rules.RRType,
	setts *filtering.Settings,
) (r *filtering.Result, err error) {
	s.serverLock.RLock()
	defer s.serverLock.RUnlock()

	res, err := s.dnsFilter.CheckHostRules(host, rrtype, setts)
	if err != nil {
		return nil, err
	}

	return &res, err
}

// checkHostBlockedServices checks the host strictly against active blocked
// services rules.  It is safe for concurrent use.
func (s *Server) checkHostBlockedServices(
	host string,
	rrtype rules.RRType,
	setts *filtering.Settings,
) (r *filtering.Result, err error) {
	s.serverLock.RLock()
	defer s.serverLock.RUnlock()

	res, err := s.dnsFilter.CheckHostBlockedServices(host, rrtype, setts)
	if err != nil {
		return nil, err
	}

	return &res, err
}

// hostRulesCheckFunc checks a hostname/IP against filtering rules.
type hostRulesCheckFunc func(
	host string,
	rrtype rules.RRType,
	setts *filtering.Settings,
) (r *filtering.Result, err error)

// filterDNSResponse checks each resource record of answer and additional
// sections of dctx.proxyCtx.Res.  It sets dctx.result and dctx.origResp if at
// least one of canonical names, IP addresses, SVCB/HTTPS targets or hints, or
// SRV targets matches the filtering rules, as well as sets dctx.proxyCtx.Res
// to the filtered response.  l and dctx must not be nil.
func (s *Server) filterDNSResponse(
	ctx context.Context,
	l *slog.Logger,
	dctx *dnsContext,
) (err error) {
	return s.filterDNSResponseWithMode(ctx, l, dctx, false)
}

func (s *Server) filterDNSResponseWithMode(
	ctx context.Context,
	l *slog.Logger,
	dctx *dnsContext,
	blockedServicesOnly bool,
) (err error) {
	setts := dctx.setts
	check := s.checkHostRules
	if blockedServicesOnly {
		if len(setts.ServicesRules) == 0 {
			return nil
		}
		check = s.checkHostBlockedServices
	} else if !setts.FilteringEnabled && len(setts.ServicesRules) == 0 {
		return nil
	}

	var res *filtering.Result
	pctx := dctx.proxyCtx
	for _, section := range [][]dns.RR{pctx.Res.Answer, pctx.Res.Extra} {
		for i, a := range section {
			host := ""
			var rrtype rules.RRType
			switch a := a.(type) {
			case *dns.CNAME:
				host = strings.TrimSuffix(a.Target, ".")
				rrtype = dns.TypeCNAME

				res, err = check(host, rrtype, setts)
			case *dns.A:
				host = a.A.String()
				rrtype = dns.TypeA

				res, err = check(host, rrtype, setts)
			case *dns.AAAA:
				host = a.AAAA.String()
				rrtype = dns.TypeAAAA

				res, err = check(host, rrtype, setts)
			case *dns.HTTPS:
				if s.conf.AAAADisabled {
					removeIPv6Hints(a)
				}

				res, err = s.filterSVCBData(a.Target, a.Value, dns.TypeHTTPS, setts, check)
			case *dns.SVCB:
				if s.conf.AAAADisabled {
					a.Value = removeIPv6HintsSlice(a.Value)
				}

				res, err = s.filterSVCBData(a.Target, a.Value, dns.TypeSVCB, setts, check)
			case *dns.SRV:
				target := strings.TrimSuffix(a.Target, ".")
				if target == "" {
					continue
				}

				res, err = check(target, dns.TypeSRV, setts)
			default:
				continue
			}

			l.DebugContext(ctx, "checked", "name", a.Header().Name)

			if err != nil {
				return fmt.Errorf("filtering answer at index %d: %w", i, err)
			} else if res != nil && res.IsFiltered {
				dctx.result = res
				dctx.origResp = pctx.Res
				pctx.Res = s.genDNSFilterMessage(ctx, l, pctx, res)

				l.DebugContext(ctx, "matched by response", "name", pctx.Req.Question[0].Name)

				return nil
			}
		}
	}

	return nil
}

// removeIPv6Hints deletes IPv6 hints from RR values.
func removeIPv6Hints(rr *dns.HTTPS) {
	rr.Value = removeIPv6HintsSlice(rr.Value)
}

func removeIPv6HintsSlice(values []dns.SVCBKeyValue) []dns.SVCBKeyValue {
	return slices.DeleteFunc(values, func(kv dns.SVCBKeyValue) (del bool) {
		_, ok := kv.(*dns.SVCBIPv6Hint)

		return ok
	})
}

// filterSVCBData checks SVCB/HTTPS target hostname and IPv4/IPv6 hints against
// filtering rules using check.
func (s *Server) filterSVCBData(
	target string,
	values []dns.SVCBKeyValue,
	rrtype rules.RRType,
	setts *filtering.Settings,
	check hostRulesCheckFunc,
) (r *filtering.Result, err error) {
	trimmedTarget := strings.TrimSuffix(target, ".")
	if trimmedTarget != "" {
		r, err = check(trimmedTarget, rrtype, setts)
		if err != nil {
			return nil, fmt.Errorf("filtering svcb target: %w", err)
		}

		if r != nil && r.IsFiltered {
			return r, nil
		}
	}

	for _, kv := range values {
		var ips []net.IP
		switch hint := kv.(type) {
		case *dns.SVCBIPv4Hint:
			ips = hint.Hint
		case *dns.SVCBIPv6Hint:
			ips = hint.Hint
		default:
			// Go on.
		}

		if len(ips) == 0 {
			continue
		}

		r, err = s.filterSVCBHintWithType(ips, rrtype, setts, check)
		if err != nil {
			return nil, fmt.Errorf("filtering svcb hints: %w", err)
		}

		if r != nil {
			return r, nil
		}
	}

	return nil, nil
}

// filterSVCBHintWithType filters SVCB hint IP addresses.
func (s *Server) filterSVCBHintWithType(
	hint []net.IP,
	rrtype rules.RRType,
	setts *filtering.Settings,
	check hostRulesCheckFunc,
) (res *filtering.Result, err error) {
	for _, h := range hint {
		res, err = check(h.String(), rrtype, setts)
		if err != nil {
			return nil, fmt.Errorf("checking rules for %s: %w", h, err)
		}

		if res != nil && res.IsFiltered {
			return res, nil
		}
	}

	return nil, nil
}

// maxBlockedServiceAnswerTTL bounds the client/proxy cache lifetime for
// allowed responses belonging to known blockable services so newly enabled
// blocks take effect quickly without toggling device Wi-Fi.
const maxBlockedServiceAnswerTTL uint32 = 30

func isBlockedServiceResponse(req, resp *dns.Msg) (ok bool) {
	if req != nil && len(req.Question) > 0 && filtering.IsKnownBlockedServiceHost(req.Question[0].Name) {
		return true
	}

	if resp == nil {
		return false
	}

	for _, section := range [][]dns.RR{resp.Answer, resp.Extra} {
		for _, rr := range section {
			switch a := rr.(type) {
			case *dns.CNAME:
				if filtering.IsKnownBlockedServiceHost(a.Target) {
					return true
				}
			case *dns.HTTPS:
				if filtering.IsKnownBlockedServiceHost(a.Target) {
					return true
				}
			case *dns.SVCB:
				if filtering.IsKnownBlockedServiceHost(a.Target) {
					return true
				}
			case *dns.SRV:
				if filtering.IsKnownBlockedServiceHost(a.Target) {
					return true
				}
			}
		}
	}

	return false
}

// clampResponseTTL returns a copy of resp with every non-OPT RR's TTL (and
// SOA minimum TTL) capped at maxTTL, or resp unchanged if all TTLs already fit.
func clampResponseTTL(resp *dns.Msg, maxTTL uint32) (clamped *dns.Msg) {
	if resp == nil {
		return nil
	}

	needsClamp := false
	for _, section := range [][]dns.RR{resp.Answer, resp.Ns, resp.Extra} {
		for _, rr := range section {
			if rr == nil || rr.Header().Rrtype == dns.TypeOPT {
				continue
			}

			if rr.Header().Ttl > maxTTL {
				needsClamp = true

				break
			}

			if soa, ok := rr.(*dns.SOA); ok && soa.Minttl > maxTTL {
				needsClamp = true

				break
			}
		}

		if needsClamp {
			break
		}
	}

	if !needsClamp {
		return resp
	}

	clamped = resp.Copy()
	for _, section := range [][]dns.RR{clamped.Answer, clamped.Ns, clamped.Extra} {
		for _, rr := range section {
			if rr == nil {
				continue
			}

			hdr := rr.Header()
			if hdr.Rrtype == dns.TypeOPT {
				continue
			}

			if hdr.Ttl > maxTTL {
				hdr.Ttl = maxTTL
			}

			if soa, ok := rr.(*dns.SOA); ok && soa.Minttl > maxTTL {
				soa.Minttl = maxTTL
			}
		}
	}

	return clamped
}

func (s *Server) clampBlockedServiceResponseTTL(dctx *dnsContext) {
	if dctx == nil || !dctx.responseFromUpstream || dctx.proxyCtx == nil || dctx.proxyCtx.Res == nil {
		return
	}

	if dctx.result != nil && dctx.result.IsFiltered {
		return
	}

	if isBlockedServiceResponse(dctx.proxyCtx.Req, dctx.proxyCtx.Res) {
		dctx.proxyCtx.Res = clampResponseTTL(dctx.proxyCtx.Res, maxBlockedServiceAnswerTTL)
	}
}
