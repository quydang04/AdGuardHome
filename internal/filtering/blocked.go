package filtering

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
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
	"||_dns.resolver.arpa^",

	// Public DoH / DoT / DoQ resolvers
	"||dns.google^",
	"||dns.google.com^",
	"||8888.google^",
	"||cloudflare-dns.com^",
	"||mozilla.cloudflare-dns.com^",
	"||chrome.cloudflare-dns.com^",
	"||family.cloudflare-dns.com^",
	"||security.cloudflare-dns.com^",
	"||odoh.cloudflare-dns.com^",
	"||one.one.one.one^",
	"||1dot1dot1dot1.cloudflare-dns.com^",
	"||dns.quad9.net^",
	"||dns9.quad9.net^",
	"||dns10.quad9.net^",
	"||dns11.quad9.net^",
	"||doh.opendns.com^",
	"||dns.opendns.com^",
	"||familyshield.opendns.com^",
	"||dns.nextdns.io^",
	"||steering.nextdns.io^",
	"||dns.adguard-dns.com^",
	"||dns.adguard.com^",
	"||family.adguard-dns.com^",
	"||unfiltered.adguard-dns.com^",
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
	"||dns.twnic.tw^",
	"||common.dot.dns.yandex.net^",
	"||dns.switch.ch^",
	"||private.canadianshield.cira.ca^",
	"||dns.libredns.gr^",
	"||doh.libredns.gr^",
	"||sky.rethinkdns.com^",
	"||dns.rethinkdns.com^",
	"||dns.surfsharkdns.com^",
	"||dns.nordvpn.com^",
	"||doh.ffmuc.net^",
	"||dns.comss.one^",
	"||dns.bebasid.com^",
	"||doh.applied-privacy.net^",
	"||dns.digitale-gesellschaft.ch^",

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
	"||nordcdn.com^",
	"||nordaccount.com^",
	"||expressvpn.com^",
	"||expressapisv2.net^",
	"||xvpn.io^",
	"||surfshark.com^",
	"||surfsharkstatus.com^",
	"||protonvpn.com^",
	"||protonvpn.net^",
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

// serviceRules maps a service ID to its filtering rules.
var serviceRules map[string][]*rules.NetworkRule

// serviceIDs contains service IDs sorted alphabetically.
var serviceIDs []string

// initBlockedServices initializes package-level blocked service data.  l must
// not be nil.
func initBlockedServices(ctx context.Context, l *slog.Logger) {
	svcLen := len(blockedServices)
	serviceIDs = make([]string, svcLen)
	serviceRules = make(map[string][]*rules.NetworkRule, svcLen)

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
	if bsvc == nil || bsvc.Schedule == nil {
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
		rules, ok := serviceRules[name]
		if !ok {
			d.logger.ErrorContext(context.TODO(), "unknown service name", "name", name)

			continue
		}

		setts.ServicesRules = append(setts.ServicesRules, ServiceEntry{
			Name:  name,
			Rules: rules,
		})
	}

	// Automatically enforce anti-bypass (public DoH/DoT, browser/OS canaries,
	// and VPN tunnel endpoints) whenever at least one blocked service is
	// active so users cannot circumvent parental service blocks until disabled.
	if len(setts.ServicesRules) > 0 && len(antiBypassRules) > 0 {
		setts.ServicesRules = append(setts.ServicesRules, ServiceEntry{
			Name:  AntiBypassServiceID,
			Rules: antiBypassRules,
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
		d.confMu.Lock()
		defer d.confMu.Unlock()

		list = d.conf.BlockedServices.IDs
	}()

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

	func() {
		d.confMu.Lock()
		defer d.confMu.Unlock()

		d.conf.BlockedServices.IDs = list
		d.logger.DebugContext(ctx, "updated blocked services list", "len", len(list))
	}()

	d.conf.ConfModifier.Apply(ctx)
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
}
