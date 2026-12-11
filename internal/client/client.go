// Package client contains types and logic dealing with AdGuard Home's DNS
// clients.
//
// TODO(a.garipov): Expand.
package client

import (
	"context"
	"encoding"
	"fmt"
	"net"
	"net/netip"
	"slices"

	"github.com/AdguardTeam/AdGuardHome/internal/whois"
	"github.com/AdguardTeam/golibs/errors"
	"github.com/AdguardTeam/golibs/netutil"
)

// ClientID is a unique identifier for a persistent client used in
// DNS-over-HTTPS, DNS-over-TLS, and DNS-over-QUIC queries.
//
// TODO(s.chzhen):  Use everywhere.
type ClientID string

// ValidateClientID returns an error if id is not a valid ClientID.
//
// TODO(s.chzhen):  Consider implementing [validate.Interface] for ClientID.
func ValidateClientID(id string) (err error) {
	err = netutil.ValidateHostnameLabel(id)
	if err != nil {
		// Replace the domain name label wrapper with our own.
		return fmt.Errorf("invalid clientid %q: %w", id, errors.Unwrap(err))
	}

	return nil
}

// isValidClientID returns false if id is not a valid ClientID.
func isValidClientID(id string) (ok bool) {
	return netutil.IsValidHostnameLabel(id)
}

// Source represents the source from which the information about the client has
// been obtained.
type Source uint8

// Clients information sources.  The order determines the priority.
const (
	SourceWHOIS Source = iota + 1
	SourceARP
	SourceRDNS
	SourceDHCP
	SourceHostsFile
	SourcePersistent
	SourceLLMNR
	SourceNetBIOS
	SourceMDNS
)

// type check
var _ fmt.Stringer = Source(0)

// String returns a human-readable name of cs.
func (cs Source) String() (s string) {
	switch cs {
	case SourceWHOIS:
		return "WHOIS"
	case SourceARP:
		return "ARP"
	case SourceRDNS:
		return "rDNS"
	case SourceDHCP:
		return "DHCP"
	case SourceHostsFile:
		return "etc/hosts"
	case SourcePersistent:
		return "persistent"
	case SourceLLMNR:
		return "LLMNR"
	case SourceNetBIOS:
		return "NetBIOS"
	case SourceMDNS:
		return "mDNS"
	default:
		return ""
	}
}

// type check
var _ encoding.TextMarshaler = Source(0)

// MarshalText implements encoding.TextMarshaler for the Source.
func (cs Source) MarshalText() (text []byte, err error) {
	return []byte(cs.String()), nil
}

// DeviceInfo carries enriched LAN client metadata discovered from network
// protocols such as mDNS/DNS-SD, NetBIOS, LLMNR, or router PTR lookups.
type DeviceInfo struct {
	Host       string
	MAC        net.HardwareAddr
	Vendor     string
	Model      string
	DeviceType string
	Source     Source
}

func (d DeviceInfo) isEmpty() bool {
	return d.Host == "" && len(d.MAC) == 0 && d.Vendor == "" && d.Model == "" && d.DeviceType == ""
}

// DeviceInfoUpdater is an optional interface implemented by [AddressUpdater]
// values that persist enriched LAN device metadata alongside hostnames.
type DeviceInfoUpdater interface {
	UpdateDeviceInfo(ctx context.Context, ip netip.Addr, info DeviceInfo)
}

// Runtime is a client information from different sources.
type Runtime struct {
	// ip is an IP address of a client.
	ip netip.Addr

	// whois is the filtered WHOIS information of a client.
	whois *whois.Info

	// mac is the hardware MAC address discovered from ARP, DHCP, or NetBIOS.
	mac net.HardwareAddr

	// vendor is the OUI hardware vendor resolved from mac.
	vendor string

	// model is the device model discovered via mDNS/DNS-SD or similar probes.
	model string

	// vendorHint stores a fallback vendor inferred from discovery protocols or
	// device names (especially helpful for randomized/private MACs).
	vendorHint string

	// deviceTypeHint stores an explicit device category tag inferred during LAN
	// discovery (e.g., from mDNS service type or model metadata).
	deviceTypeHint string

	// isRandomizedMAC is true when mac has the locally-administered unicast
	// bit set.
	isRandomizedMAC bool

	// arp is the ARP information of a client.  nil indicates that there is no
	// information from the source.  Empty non-nil slice indicates that the data
	// from the source is present, but empty.
	arp []string

	// rdns is the RDNS information of a client.  nil indicates that there is no
	// information from the source.  Empty non-nil slice indicates that the data
	// from the source is present, but empty.
	rdns []string

	// lan stores hostnames discovered by LAN discovery protocols (mDNS, NetBIOS,
	// LLMNR), ordered below DHCP/hostsFile and above generic ARP/rDNS.
	lan []string

	// lanSource records the specific discovery protocol that populated lan.
	lanSource Source

	// dhcp is the DHCP information of a client.  nil indicates that there is no
	// information from the source.  Empty non-nil slice indicates that the data
	// from the source is present, but empty.
	dhcp []string

	// hostsFile is the information from the hosts file.  nil indicates that
	// there is no information from the source.  Empty non-nil slice indicates
	// that the data from the source is present, but empty.
	hostsFile []string
}

// NewRuntime constructs a new runtime client.  ip must be valid IP address.
//
// TODO(s.chzhen):  Validate IP address.
func NewRuntime(ip netip.Addr) (r *Runtime) {
	return &Runtime{
		ip: ip,
	}
}

// Info returns a client information from the highest-priority source.
func (r *Runtime) Info() (cs Source, host string) {
	lanSrc := r.lanSource
	if lanSrc == 0 {
		lanSrc = SourceMDNS
	}

	// First pass: prefer the highest-priority source that has a non-empty
	// hostname so an empty ARP/DHCP entry never shadows discovered names.
	switch {
	case len(r.hostsFile) > 0 && r.hostsFile[0] != "":
		return SourceHostsFile, r.hostsFile[0]
	case len(r.dhcp) > 0 && r.dhcp[0] != "":
		return SourceDHCP, r.dhcp[0]
	case len(r.lan) > 0 && r.lan[0] != "":
		return lanSrc, r.lan[0]
	case len(r.rdns) > 0 && r.rdns[0] != "":
		return SourceRDNS, r.rdns[0]
	case len(r.arp) > 0 && r.arp[0] != "":
		return SourceARP, r.arp[0]
	}

	// Second pass: preserve highest-priority empty-host source for source tag
	// visibility when no hostname is known anywhere.
	switch {
	case r.hostsFile != nil:
		return SourceHostsFile, ""
	case r.dhcp != nil:
		return SourceDHCP, ""
	case r.lan != nil:
		return lanSrc, ""
	case r.rdns != nil:
		return SourceRDNS, ""
	case r.arp != nil:
		return SourceARP, ""
	case r.whois != nil:
		return SourceWHOIS, ""
	default:
		return 0, ""
	}
}

// setInfo sets a host as a client information from the cs.
func (r *Runtime) setInfo(cs Source, hosts []string) {
	// TODO(s.chzhen):  Use contract where hosts must contain non-empty host.
	if len(hosts) == 1 && hosts[0] == "" {
		hosts = []string{}
	}

	switch cs {
	case SourceARP:
		r.arp = hosts
	case SourceRDNS:
		r.rdns = hosts
	case SourceDHCP:
		r.dhcp = hosts
	case SourceHostsFile:
		r.hostsFile = hosts
	case SourceMDNS, SourceNetBIOS, SourceLLMNR:
		r.lan = hosts
		r.lanSource = cs
	}
}

// setDeviceInfo stores enriched LAN metadata on r without clobbering existing
// higher-confidence hardware MAC or model data unless missing.
func (r *Runtime) setDeviceInfo(info DeviceInfo) {
	if info.Host != "" {
		if info.Source == SourceRDNS {
			if len(r.rdns) == 0 {
				r.rdns = []string{info.Host}
			}
		} else {
			r.lan = []string{info.Host}
			if info.Source != 0 {
				r.lanSource = info.Source
			} else {
				r.lanSource = SourceMDNS
			}
		}
	}

	if len(r.mac) == 0 && len(info.MAC) > 0 {
		r.setMAC(info.MAC)
	}

	if info.Model != "" {
		r.model = info.Model
	}
	if info.Vendor != "" {
		r.vendorHint = info.Vendor
	}
	if info.DeviceType != "" {
		r.deviceTypeHint = info.DeviceType
	}
}

// WHOIS returns a copy of WHOIS client information.
func (r *Runtime) WHOIS() (info *whois.Info) {
	return r.whois.Clone()
}

// setWHOIS sets a WHOIS client information.  info must be non-nil.
func (r *Runtime) setWHOIS(info *whois.Info) {
	r.whois = info
}

// MAC returns a copy of the discovered MAC address, or nil if unknown.
func (r *Runtime) MAC() (mac net.HardwareAddr) {
	return slices.Clone(r.mac)
}

// Vendor returns the OUI vendor name resolved for the client's MAC address.
func (r *Runtime) Vendor() (vendor string) {
	return r.vendor
}

// EffectiveVendor returns the resolved OUI vendor when known, falling back to
// discovery vendor hints or hostname/model brand inference (such as Apple iPhones
// using randomized MACs).
func (r *Runtime) EffectiveVendor() (vendor string) {
	if r.vendor != "" {
		return r.vendor
	}
	if r.vendorHint != "" {
		return r.vendorHint
	}

	_, host := r.Info()

	return InferVendorFromName(host, r.model)
}

// Model returns the discovered hardware model name if known.
func (r *Runtime) Model() (model string) {
	return r.model
}

// DeviceType returns the normalized device category icon tag for r.
func (r *Runtime) DeviceType() string {
	_, host := r.Info()

	return InferDeviceTypeWithHints(host, r.EffectiveVendor(), r.model, r.deviceTypeHint)
}

// IsRandomizedMAC returns true if the client's MAC address is locally
// administered (randomized/private MAC).
func (r *Runtime) IsRandomizedMAC() (ok bool) {
	return r.isRandomizedMAC
}

// setMAC records mac and resolves its IEEE OUI vendor name.
func (r *Runtime) setMAC(mac net.HardwareAddr) {
	if len(mac) == 0 {
		return
	}

	r.mac = slices.Clone(mac)
	r.vendor, r.isRandomizedMAC = LookupMACVendor(mac)
}

// unset clears a cs information.
func (r *Runtime) unset(cs Source) {
	switch cs {
	case SourceWHOIS:
		r.whois = nil
	case SourceARP:
		r.arp = nil
	case SourceRDNS:
		r.rdns = nil
	case SourceDHCP:
		r.dhcp = nil
	case SourceHostsFile:
		r.hostsFile = nil
	case SourceMDNS, SourceNetBIOS, SourceLLMNR:
		r.lan = nil
		r.lanSource = 0
	}
}

// isEmpty returns true if there is no information from any source.
func (r *Runtime) isEmpty() (ok bool) {
	return r.whois == nil &&
		len(r.mac) == 0 &&
		r.arp == nil &&
		r.rdns == nil &&
		r.lan == nil &&
		r.dhcp == nil &&
		r.hostsFile == nil &&
		r.model == "" &&
		r.vendorHint == "" &&
		r.deviceTypeHint == ""
}

// Addr returns an IP address of the client.
func (r *Runtime) Addr() (ip netip.Addr) {
	return r.ip
}

// clone returns a deep copy of the runtime client.  If r is nil, c is nil.
func (r *Runtime) clone() (c *Runtime) {
	if r == nil {
		return nil
	}

	return &Runtime{
		ip:              r.ip,
		whois:           r.whois.Clone(),
		mac:             slices.Clone(r.mac),
		vendor:          r.vendor,
		model:           r.model,
		vendorHint:      r.vendorHint,
		deviceTypeHint:  r.deviceTypeHint,
		isRandomizedMAC: r.isRandomizedMAC,
		arp:             slices.Clone(r.arp),
		rdns:            slices.Clone(r.rdns),
		lan:             slices.Clone(r.lan),
		lanSource:       r.lanSource,
		dhcp:            slices.Clone(r.dhcp),
		hostsFile:       slices.Clone(r.hostsFile),
	}
}
