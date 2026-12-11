package filtering

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/AdguardTeam/AdGuardHome/internal/aghhttp"
	"github.com/AdguardTeam/AdGuardHome/internal/filtering/rulelist"
	"github.com/AdguardTeam/AdGuardHome/internal/schedule"
	"github.com/AdguardTeam/golibs/errors"
	"github.com/AdguardTeam/golibs/logutil/slogutil"
	"github.com/AdguardTeam/golibs/validate"
	"github.com/AdguardTeam/urlfilter/rules"
)

// AntiBypassServiceID is the synthetic service ID used when blocked-service
// anti-bypass hardening (DoH/DoT, canary, and VPN bypass rules) matches.
const AntiBypassServiceID = "anti_bypass"

// antiBypassRules contains compiled rules that block public DoH/DoT resolvers,
// browser/OS bypass canaries, and common VPN tunnel endpoints whenever at least
// one blocked service is active.
var antiBypassRules []*rules.NetworkRule

// bypassCanarySuffixes are canary hostnames that require NXDOMAIN to force
// browsers and operating systems to disable encrypted DNS / Private Relay.
var bypassCanarySuffixes = []string{
	"use-application-dns.net",
	"mask.icloud.com",
	"mask-h2.icloud.com",
	"mask-api.icloud.com",
	"mask-canary.icloud.com",
	"mask-canary.v.aaplimg.com",
	"mask.apple-dns.net",
	"mask-t.apple-dns.net",
	"mask-api.fe.apple-dns.net",
	"mask-api.fe2.apple-dns.net",
	"canary.apple-dns.net",
	"doh.dns.apple.com",
	"doh-dns-apple-com.v.aaplimg.com",
	"_dns.resolver.arpa",
}

// antiBypassRuleTexts blocks known public DoH/DoT endpoints, browser/OS DoH &
// Private Relay canaries, and popular VPN bypass infrastructure.  AdGuard Home's
// own upstream queries do not go through client CheckHost, so upstream DoH/DoT
// configured on the server continues working normally.
var antiBypassRuleTexts = []string{
	// Browser / OS DoH, DDR, and Private Relay canaries
	"||use-application-dns.net^",
	"||mask.icloud.com^",
	"||mask-h2.icloud.com^",
	"||mask-api.icloud.com^",
	"||mask-canary.icloud.com^",
	"||mask-canary.v.aaplimg.com^",
	"||mask.apple-dns.net^",
	"||mask-t.apple-dns.net^",
	"||mask-api.fe.apple-dns.net^",
	"||mask-api.fe2.apple-dns.net^",
	"||canary.apple-dns.net^",
	"||doh.dns.apple.com^",
	"||doh-dns-apple-com.v.aaplimg.com^",
	"||_dns.resolver.arpa^",

	// Public DoH / DoT / DoQ resolvers
	"||dns.google^",
	"||dns.google.com^",
	"||dns64.dns.google^",
	"||8888.google^",
	"||cloudflare-dns.com^",
	"||mozilla.cloudflare-dns.com^",
	"||chrome.cloudflare-dns.com^",
	"||family.cloudflare-dns.com^",
	"||security.cloudflare-dns.com^",
	"||odoh.cloudflare-dns.com^",
	"||dns.cloudflare.com^",
	"||one.one.one.one^",
	"||1dot1dot1dot1.cloudflare-dns.com^",
	"||cloudflare-gateway.com^",
	"||cloudflarewarp.com^",
	"||dns.quad9.net^",
	"||dns9.quad9.net^",
	"||dns10.quad9.net^",
	"||dns11.quad9.net^",
	"||dns12.quad9.net^",
	"||dns13.quad9.net^",
	"||dns-ecs.quad9.net^",
	"||doh.opendns.com^",
	"||dns.opendns.com^",
	"||familyshield.opendns.com^",
	"||doh.familyshield.opendns.com^",
	"||doh.sandbox.opendns.com^",
	"||doh.umbrella.com^",
	"||dns.umbrella.com^",
	"||dns.nextdns.io^",
	"||dns1.nextdns.io^",
	"||dns2.nextdns.io^",
	"||edge.nextdns.io^",
	"||steering.nextdns.io^",
	"||dns.adguard-dns.com^",
	"||d.adguard-dns.com^",
	"||dns.adguard.com^",
	"||family.adguard-dns.com^",
	"||unfiltered.adguard-dns.com^",
	"||dns-family.adguard.com^",
	"||dns-unfiltered.adguard.com^",
	"||dns.controld.com^",
	"||freedns.controld.com^",
	"||doh.cleanbrowsing.org^",
	"||dns.sb^",
	"||doh.sb^",
	"||doh.dns.sb^",
	"||dns.mullvad.net^",
	"||doh.mullvad.net^",
	"||dns.alidns.com^",
	"||dns.pub^",
	"||doh.pub^",
	"||dot.pub^",
	"||doh.360.cn^",
	"||dot.360.cn^",
	"||dns.twnic.tw^",
	"||common.dot.dns.yandex.net^",
	"||dns.switch.ch^",
	"||private.canadianshield.cira.ca^",
	"||dns.libredns.gr^",
	"||doh.libredns.gr^",
	"||sky.rethinkdns.com^",
	"||dns.rethinkdns.com^",
	"||basic.rethinkdns.com^",
	"||max.rethinkdns.com^",
	"||dns.surfsharkdns.com^",
	"||dns.nordvpn.com^",
	"||doh.ffmuc.net^",
	"||dns.comss.one^",
	"||dns.bebasid.com^",
	"||doh.applied-privacy.net^",
	"||dns.digitale-gesellschaft.ch^",
	"||dns0.eu^",
	"||joindns4.eu^",
	"||wikimedia-dns.org^",
	"||doh.wikimedia.org^",
	"||ordns.he.net^",
	"||doh.xfinity.com^",
	"||odvr.nic.cz^",
	"||dnsforge.de^",
	"||ahadns.net^",
	"||ahadns.com^",
	"||doh.dnswarden.com^",
	"||dns.rabbitdns.org^",
	"||dns.decloudus.com^",
	"||public.dns.iij.jp^",
	"||kaitain.restena.lu^",
	"||doh.qis.io^",
	"||doh.onedns.net^",
	"||doh-pure.onedns.net^",
	"||doh.tiar.app^",
	"||doh.tiarap.org^",
	"||dns.tiar.app^",
	"||doh.seby.io^",
	"||dot.seby.io^",
	"||dns.nixnet.xyz^",
	"||censurfridns.dk^",
	"||dns.beparanoid.de^",
	"||doh.securedns.eu^",
	"||dot.securedns.eu^",
	"||doh.powerdns.org^",
	"||dns.hostux.net^",
	"||dns.aa.net.uk^",
	"||dns.pumplex.com^",

	// Built-in browser VPNs & common VPN bypass apps
	"||api.sec-tunnel.com^",
	"||sitecheck2.opera.com^",
	"||vpn.opera.com^",
	"||guardianapp.com^",
	"||adguard-vpn.com^",
	"||adguardvpn-api.com^",
	"||cloudflareclient.com^",
	"||warp.plus^",
	"||1111-releases.s3.amazonaws.com^",
	"||nordvpn.com^",
	"||nordvpn.net^",
	"||nordvpn.org^",
	"||nordvpn.co^",
	"||nordvpn.io^",
	"||nord-apps.com^",
	"||nordvpnteams.com^",
	"||nordvpnmedia.com^",
	"||nordsec.com^",
	"||nordlynx.com^",
	"||nordv.pn^",
	"||nordcdn.com^",
	"||nordaccount.com^",
	"||zwyr157wwiu6eior.com^",
	"||icpsuawn1zy5amys.com^",
	"||expressvpn.com^",
	"||expressvpn.net^",
	"||expressvpn.org^",
	"||expressvpn.io^",
	"||expressapisv1.net^",
	"||expressapisv2.net^",
	"||expressapisv3.net^",
	"||xvpncdn.com^",
	"||xvpn.com^",
	"||xvpn.io^",
	"||getxvpn.com^",
	"||surfshark.com^",
	"||surfshark.net^",
	"||surfshark.org^",
	"||surfshark.io^",
	"||surfshark.app^",
	"||surfsharkdns.com^",
	"||surfsharkstatus.com^",
	"||protonvpn.com^",
	"||protonvpn.net^",
	"||protonvpn.ch^",
	"||vpn-api.proton.me^",
	"||windscribe.com^",
	"||tunnelbear.com^",
	"||hotspotshield.com^",
	"||anchorfree.com^",
	"||hsselite.com^",
	"||psiphon.ca^",
	"||psiphon3.com^",
	"||getlantern.org^",
	"||mullvad.net^",
	"||hide.me^",
	"||cyberghostvpn.com^",
	"||privateinternetaccess.com^",
	"||torproject.org^",
	"||urban-vpn.com^",
	"||urbanvpn.com^",
	"||hola.org^",
	"||holacdn.com^",
	"||touchvpn.net^",
	"||betternet.co^",
	"||browsec.com^",
	"||veepn.com^",
	"||veepn.net^",
	"||zenmate.com^",
	"||setupvpn.com^",
	"||hoxx.com^",
	"||freevpnplanet.com^",
	"||planetvpn.com^",
	"||octohide.com^",
	"||getoutline.org^",
	"||ultrasurf.us^",
	"||ultrareach.com^",
	"||ipvanish.com^",
	"||purevpn.com^",
	"||purevpn.net^",
	"||vyprvpn.com^",
	"||privatevpn.com^",
	"||vpnifyapp.com^",
	"||turbovpn.com^",
	"||supervpn.app^",
	"||thundervpn.com^",
}

// IsBypassCanaryHost returns true if host is a well-known canary domain used by
// browsers or operating systems to auto-enable DoH, DDR, or Private Relay.
func IsBypassCanaryHost(host string) (ok bool) {
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	for _, sfx := range bypassCanarySuffixes {
		if h == sfx || strings.HasSuffix(h, "."+sfx) {
			return true
		}
	}

	return false
}

// serviceRuleMatcher accelerates blocked-service rule lookups from O(N rules)
// to O(domain labels) via a precompiled domain suffix index for standard
// "||domain^" rules, while delegating modifier/wildcard rules to fallback.
type serviceRuleMatcher struct {
	suffixes map[string]*rules.NetworkRule
	fallback []*rules.NetworkRule
}

// extractSimpleDomainPattern extracts the lowercase domain if text is a pure
// "||domain^" rule with no wildcards, modifiers, or regex characters.
func extractSimpleDomainPattern(text string) (dom string, ok bool) {
	if !strings.HasPrefix(text, "||") || !strings.HasSuffix(text, "^") {
		return "", false
	}

	dom = text[2 : len(text)-1]
	if dom == "" || strings.HasPrefix(dom, ".") || strings.HasSuffix(dom, ".") || strings.Contains(dom, "..") {
		return "", false
	}

	for i := range len(dom) {
		c := dom[i]
		isValid := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '.' || c == '_'
		if !isValid {
			return "", false
		}
	}

	return dom, true
}

func newServiceRuleMatcher(netRules []*rules.NetworkRule) (m *serviceRuleMatcher) {
	m = &serviceRuleMatcher{
		suffixes: make(map[string]*rules.NetworkRule, len(netRules)),
	}

	for _, r := range netRules {
		if dom, ok := extractSimpleDomainPattern(r.Text()); ok {
			if _, exists := m.suffixes[dom]; !exists {
				m.suffixes[dom] = r
			}

			continue
		}

		m.fallback = append(m.fallback, r)
	}

	return m
}

func (m *serviceRuleMatcher) match(host string, req *rules.Request) (matched *rules.NetworkRule) {
	for _, r := range m.fallback {
		if r.Match(req) {
			return r
		}
	}

	if len(m.suffixes) > 0 && host != "" {
		rem := host
		for {
			if r, ok := m.suffixes[rem]; ok {
				return r
			}

			dot := strings.IndexByte(rem, '.')
			if dot < 0 || dot+1 >= len(rem) {
				break
			}
			rem = rem[dot+1:]
		}
	}

	return nil
}

func (m *serviceRuleMatcher) matchHost(host string) (ok bool) {
	if len(m.suffixes) > 0 && host != "" {
		rem := host
		for {
			if _, hit := m.suffixes[rem]; hit {
				return true
			}

			dot := strings.IndexByte(rem, '.')
			if dot < 0 || dot+1 >= len(rem) {
				break
			}
			rem = rem[dot+1:]
		}
	}

	if len(m.fallback) > 0 {
		req := rules.NewRequestForHostname(host)
		for _, r := range m.fallback {
			if r.Match(req) {
				return true
			}
		}
	}

	return false
}

// serviceRules maps a service ID to its filtering rules.
var serviceRules map[string][]*rules.NetworkRule

// serviceMatchers maps a service ID to its compiled matcher.
var serviceMatchers map[string]*serviceRuleMatcher

// antiBypassMatcher is the compiled matcher for antiBypassRules.
var antiBypassMatcher *serviceRuleMatcher

// allServicesMatcher holds a lock-free combined matcher covering every
// service rule and anti-bypass rule so allowed responses for blockable services
// can be TTL-clamped in O(labels).
var allServicesMatcher atomic.Pointer[serviceRuleMatcher]

// IsKnownBlockedServiceHost returns true if host matches any built-in blocked
// service or anti-bypass rule.  It is safe for concurrent use.
func IsKnownBlockedServiceHost(host string) (ok bool) {
	m := allServicesMatcher.Load()
	if m == nil {
		return false
	}

	h := strings.ToLower(strings.TrimSuffix(host, "."))
	if h == "" {
		return false
	}

	return m.matchHost(h)
}

// serviceIDs contains service IDs sorted alphabetically.
var serviceIDs []string

// initBlockedServices initializes package-level blocked service data.  l must
// not be nil.
func initBlockedServices(ctx context.Context, l *slog.Logger) {
	svcLen := len(blockedServices)
	serviceIDs = make([]string, svcLen)
	serviceRules = make(map[string][]*rules.NetworkRule, svcLen)
	serviceMatchers = make(map[string]*serviceRuleMatcher, svcLen)

	allRules := make([]*rules.NetworkRule, 0, 2048)
	for i, s := range blockedServices {
		netRules := make([]*rules.NetworkRule, 0, len(s.Rules))
		for _, text := range s.Rules {
			rule, err := rules.NewNetworkRule(text, rulelist.IDBlockedService)
			if err == nil {
				netRules = append(netRules, rule)

				continue
			}

			l.ErrorContext(
				ctx,
				"parsing blocked service rule",
				"svc", s.ID,
				"rule", text,
				slogutil.KeyError, err,
			)
		}

		serviceIDs[i] = s.ID
		serviceRules[s.ID] = netRules
		serviceMatchers[s.ID] = newServiceRuleMatcher(netRules)
		allRules = append(allRules, netRules...)
	}

	slices.Sort(serviceIDs)

	antiBypassRules = make([]*rules.NetworkRule, 0, len(antiBypassRuleTexts))
	for _, text := range antiBypassRuleTexts {
		rule, err := rules.NewNetworkRule(text, rulelist.IDBlockedService)
		if err != nil {
			l.ErrorContext(
				ctx,
				"parsing anti-bypass rule",
				"rule", text,
				slogutil.KeyError, err,
			)

			continue
		}

		antiBypassRules = append(antiBypassRules, rule)
	}
	antiBypassMatcher = newServiceRuleMatcher(antiBypassRules)
	allRules = append(allRules, antiBypassRules...)
	allServicesMatcher.Store(newServiceRuleMatcher(allRules))

	l.DebugContext(ctx, "initialized services", "svc_len", svcLen)
}

// BlockedServices is the configuration of blocked services.
//
// TODO(s.chzhen):  Move to a higher-level package to allow importing the client
// package into the filtering package.
type BlockedServices struct {
	// Schedule is blocked services schedule for every day of the week.
	Schedule *schedule.Weekly `json:"schedule" yaml:"schedule"`

	// IDs is the names of blocked services.
	IDs []string `json:"ids" yaml:"ids"`
}

// Clone returns a deep copy of blocked services.
func (s *BlockedServices) Clone() (c *BlockedServices) {
	if s == nil {
		return nil
	}

	return &BlockedServices{
		Schedule: s.Schedule.Clone(),
		IDs:      slices.Clone(s.IDs),
	}
}

// FilterUnknownIDs filters out unknown service IDs within s and logs them at
// warning level.  It does nothing if s is nil.
func (s *BlockedServices) FilterUnknownIDs(ctx context.Context, logger *slog.Logger) {
	if s == nil {
		// [BlockedServices.Validate] handles this case.
		return
	}

	s.IDs = slices.DeleteFunc(s.IDs, func(id string) (ok bool) {
		_, isKnown := serviceRules[id]
		if !isKnown {
			logger.WarnContext(ctx, "filtered unknown service", "id", id)
		}

		return !isKnown
	})
}

// type check
var _ validate.Interface = (*BlockedServices)(nil)

// Validate implements the [validate.Interface] interface for *BlockedServices.
func (s *BlockedServices) Validate() (err error) {
	if s == nil {
		return errors.ErrNoValue
	}

	var errs []error
	for _, id := range s.IDs {
		_, ok := serviceRules[id]
		if !ok {
			errs = append(errs, fmt.Errorf("unknown blocked-service %q", id))
		}
	}

	return errors.Join(errs...)
}

// ApplyBlockedServices - set blocked services settings for this DNS request
func (d *DNSFilter) ApplyBlockedServices(setts *Settings) {
	d.confMu.RLock()
	defer d.confMu.RUnlock()

	setts.ServicesRules = []ServiceEntry{}

	bsvc := d.conf.BlockedServices
	if bsvc == nil || len(bsvc.IDs) == 0 {
		return
	}

	// TODO(s.chzhen):  Use startTime from [dnsforward.dnsContext].
	if !bsvc.Schedule.Contains(time.Now()) {
		d.ApplyBlockedServicesList(setts, bsvc.IDs)
	}
}

// ApplyBlockedServicesList appends filtering rules to the settings.
func (d *DNSFilter) ApplyBlockedServicesList(setts *Settings, list []string) {
	for _, name := range list {
		netRules, ok := serviceRules[name]
		if !ok {
			d.logger.ErrorContext(context.TODO(), "unknown service name", "name", name)

			continue
		}

		setts.ServicesRules = append(setts.ServicesRules, ServiceEntry{
			Name:    name,
			Rules:   netRules,
			matcher: serviceMatchers[name],
		})
	}

	// Automatically enforce anti-bypass (public DoH/DoT, browser/OS canaries,
	// and VPN tunnel endpoints) whenever at least one blocked service is
	// active so users cannot circumvent parental service blocks until disabled.
	if len(setts.ServicesRules) > 0 && len(antiBypassRules) > 0 {
		setts.ServicesRules = append(setts.ServicesRules, ServiceEntry{
			Name:    AntiBypassServiceID,
			Rules:   antiBypassRules,
			matcher: antiBypassMatcher,
		})
	}
}

func (d *DNSFilter) handleBlockedServicesIDs(w http.ResponseWriter, r *http.Request) {
	aghhttp.WriteJSONResponseOK(r.Context(), d.logger, w, r, serviceIDs)
}

func (d *DNSFilter) handleBlockedServicesAll(w http.ResponseWriter, r *http.Request) {
	aghhttp.WriteJSONResponseOK(r.Context(), d.logger, w, r, struct {
		BlockedServices []blockedService `json:"blocked_services"`
		ServiceGroups   []serviceGroup   `json:"groups"`
	}{
		BlockedServices: blockedServices,
		ServiceGroups:   serviceGroups,
	})
}

// handleBlockedServicesList is the handler for the GET
// /control/blocked_services/list HTTP API.
//
// Deprecated:  Use handleBlockedServicesGet.
func (d *DNSFilter) handleBlockedServicesList(w http.ResponseWriter, r *http.Request) {
	var list []string
	func() {
		d.confMu.RLock()
		defer d.confMu.RUnlock()

		if d.conf.BlockedServices != nil {
			list = slices.Clone(d.conf.BlockedServices.IDs)
		}
	}()

	if list == nil {
		list = []string{}
	}

	aghhttp.WriteJSONResponseOK(r.Context(), d.logger, w, r, list)
}

// handleBlockedServicesSet is the handler for the POST
// /control/blocked_services/set HTTP API.
//
// Deprecated:  Use handleBlockedServicesUpdate.
func (d *DNSFilter) handleBlockedServicesSet(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	list := []string{}
	err := json.NewDecoder(r.Body).Decode(&list)
	if err != nil {
		aghhttp.ErrorAndLog(ctx, d.logger, r, w, http.StatusBadRequest, "json.Decode: %s", err)

		return
	}

	if list == nil {
		list = []string{}
	}

	func() {
		d.confMu.Lock()
		defer d.confMu.Unlock()

		if d.conf.BlockedServices == nil {
			d.conf.BlockedServices = &BlockedServices{
				Schedule: schedule.EmptyWeekly(),
			}
		}
		d.conf.BlockedServices.IDs = list
		d.logger.DebugContext(ctx, "updated blocked services list", "len", len(list))
	}()

	d.conf.ConfModifier.Apply(ctx)
	if cb := d.conf.OnBlockedServicesChanged; cb != nil {
		cb()
	}
}

// handleBlockedServicesGet is the handler for the GET
// /control/blocked_services/get HTTP API.
func (d *DNSFilter) handleBlockedServicesGet(w http.ResponseWriter, r *http.Request) {
	var bsvc *BlockedServices
	func() {
		d.confMu.RLock()
		defer d.confMu.RUnlock()

		bsvc = d.conf.BlockedServices.Clone()
	}()

	if bsvc == nil {
		bsvc = &BlockedServices{
			Schedule: schedule.EmptyWeekly(),
			IDs:      []string{},
		}
	} else {
		if bsvc.IDs == nil {
			bsvc.IDs = []string{}
		}
		if bsvc.Schedule == nil {
			bsvc.Schedule = schedule.EmptyWeekly()
		}
	}

	aghhttp.WriteJSONResponseOK(r.Context(), d.logger, w, r, bsvc)
}

// handleBlockedServicesUpdate is the handler for the PUT
// /control/blocked_services/update HTTP API.
func (d *DNSFilter) handleBlockedServicesUpdate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	l := d.logger

	bsvc := &BlockedServices{}
	err := json.NewDecoder(r.Body).Decode(bsvc)
	if err != nil {
		aghhttp.ErrorAndLog(ctx, l, r, w, http.StatusBadRequest, "json.Decode: %s", err)

		return
	}

	err = bsvc.Validate()
	if err != nil {
		aghhttp.ErrorAndLog(ctx, l, r, w, http.StatusUnprocessableEntity, "validating: %s", err)

		return
	}

	if bsvc.IDs == nil {
		bsvc.IDs = []string{}
	}
	if bsvc.Schedule == nil {
		bsvc.Schedule = schedule.EmptyWeekly()
	}

	func() {
		d.confMu.Lock()
		defer d.confMu.Unlock()

		d.conf.BlockedServices = bsvc
	}()

	l.DebugContext(ctx, "updated blocked services schedule", "len", len(bsvc.IDs))

	d.conf.ConfModifier.Apply(ctx)
	if cb := d.conf.OnBlockedServicesChanged; cb != nil {
		cb()
	}
}
