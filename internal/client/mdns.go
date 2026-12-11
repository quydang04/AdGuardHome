package client

import (
	"context"
	"encoding/hex"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
	"golang.org/x/net/ipv4"
)

const (
	mdnsMulticastAddr  = "224.0.0.251:5353"
	mdnsEntryTTL       = 30 * time.Minute
	mdnsBrowseInterval = 3 * time.Minute
	maxMDNSEntries     = 4096
)

var mdnsBrowseServices = []string{
	"_companion-link._tcp.local.",
	"_airplay._tcp.local.",
	"_raop._tcp.local.",
	"_apple-mobdev2._tcp.local.",
	"_device-info._tcp.local.",
	"_googlecast._tcp.local.",
	"_hap._tcp.local.",
	"_ipp._tcp.local.",
	"_ipps._tcp.local.",
	"_printer._tcp.local.",
	"_smb._tcp.local.",
	"_workstation._tcp.local.",
}

type mdnsIPRecord struct {
	hostname     string
	hostKey      string
	friendlyName string
	instanceKey  string
	expiresAt    time.Time
}

type mdnsMetaRecord struct {
	friendlyName string
	targetHost   string
	model        string
	vendor       string
	deviceType   string
	expiresAt    time.Time
}

// mdnsMonitor passively listens to LAN mDNS/DNS-SD announcements and sends
// periodic lightweight DNS-SD browse queries so devices such as iPhone, iPad,
// Mac, Chromecast, Smart TVs, and printers are identified with both friendly
// names and hardware model metadata.
type mdnsMonitor struct {
	cancel context.CancelFunc
	pc     net.PacketConn
	wg     sync.WaitGroup

	mu         sync.RWMutex
	byIP       map[netip.Addr]mdnsIPRecord
	byHost     map[string]mdnsMetaRecord
	byInstance map[string]mdnsMetaRecord
}

func newMDNSMonitor() *mdnsMonitor {
	ctx, cancel := context.WithCancel(context.Background())
	m := &mdnsMonitor{
		cancel:     cancel,
		byIP:       make(map[netip.Addr]mdnsIPRecord),
		byHost:     make(map[string]mdnsMetaRecord),
		byInstance: make(map[string]mdnsMetaRecord),
	}

	lc := net.ListenConfig{
		Control: setMDNSSocketReuse,
	}
	pc, err := lc.ListenPacket(ctx, "udp4", ":5353")
	if err != nil {
		// Port 5353 may be unavailable in restricted sandboxes or without
		// SO_REUSEPORT; active unicast/ephemeral queries remain available.
		return m
	}

	group := &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251)}
	p4 := ipv4.NewPacketConn(pc)
	joinedAny := false
	if ifaces, ifErr := net.Interfaces(); ifErr == nil {
		for i := range ifaces {
			iface := &ifaces[i]
			if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagMulticast == 0 || iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			if isVirtualContainerInterface(iface.Name) {
				continue
			}
			if jErr := p4.JoinGroup(iface, group); jErr == nil {
				joinedAny = true
			}
		}
	}
	if !joinedAny {
		if jErr := p4.JoinGroup(nil, group); jErr != nil {
			_ = pc.Close()

			return m
		}
	}
	_ = p4.SetMulticastTTL(255)
	_ = p4.SetMulticastLoopback(true)

	m.pc = pc

	m.wg.Add(2)
	go m.readLoop()
	go m.browseLoop(ctx)

	return m
}

func (m *mdnsMonitor) Close() error {
	if m == nil {
		return nil
	}
	m.cancel()
	var err error
	if m.pc != nil {
		err = m.pc.Close()
	}
	m.wg.Wait()

	return err
}

func (m *mdnsMonitor) readLoop() {
	defer m.wg.Done()

	buf := make([]byte, 4096)
	for {
		n, addr, err := m.pc.ReadFrom(buf)
		if err != nil {
			return
		}

		var srcIP netip.Addr
		if udpAddr, ok := addr.(*net.UDPAddr); ok {
			if parsed, pOK := netip.AddrFromSlice(udpAddr.IP); pOK {
				srcIP = parsed.Unmap()
			}
		}

		m.processPacket(buf[:n], srcIP, time.Now())
	}
}

func (m *mdnsMonitor) browseLoop(ctx context.Context) {
	defer m.wg.Done()

	m.sendBrowseQuery()

	ticker := time.NewTicker(mdnsBrowseInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.sendBrowseQuery()
		}
	}
}

func (m *mdnsMonitor) sendBrowseQuery() {
	if m.pc == nil {
		return
	}

	raddr, err := net.ResolveUDPAddr("udp4", mdnsMulticastAddr)
	if err != nil {
		return
	}

	questions := make([]dns.Question, 0, len(mdnsBrowseServices))
	for _, svc := range mdnsBrowseServices {
		questions = append(questions, dns.Question{
			Name:   svc,
			Qtype:  dns.TypePTR,
			Qclass: dns.ClassINET,
		})
	}

	msg := &dns.Msg{
		MsgHdr:   dns.MsgHdr{Id: 0},
		Question: questions,
	}
	pkt, err := msg.Pack()
	if err != nil {
		return
	}

	_, _ = m.pc.WriteTo(pkt, raddr)
}

func (m *mdnsMonitor) processPacket(pkt []byte, srcIP netip.Addr, now time.Time) {
	var msg dns.Msg
	if err := msg.Unpack(pkt); err != nil {
		return
	}

	type parsedMeta struct {
		friendlyName string
		targetHost   string
		model        string
		vendor       string
		deviceType   string
	}

	hostToIPs := make(map[string][]netip.Addr)
	hostKeyToDisplay := make(map[string]string)
	ipToPTR := make(map[netip.Addr]string)
	svcMeta := make(map[string]*parsedMeta)
	hostMeta := make(map[string]*parsedMeta)

	getSvcMeta := func(key string) *parsedMeta {
		if key == "" {
			return nil
		}
		pm, ok := svcMeta[key]
		if !ok {
			pm = &parsedMeta{}
			svcMeta[key] = pm
		}

		return pm
	}
	getHostMeta := func(key string) *parsedMeta {
		if key == "" {
			return nil
		}
		pm, ok := hostMeta[key]
		if !ok {
			pm = &parsedMeta{}
			hostMeta[key] = pm
		}

		return pm
	}

	allRRs := make([]dns.RR, 0, len(msg.Answer)+len(msg.Extra))
	allRRs = append(allRRs, msg.Answer...)
	allRRs = append(allRRs, msg.Extra...)

	for _, rr := range allRRs {
		switch rec := rr.(type) {
		case *dns.A:
			ip, ok := netip.AddrFromSlice(rec.A)
			if !ok {
				continue
			}
			ip = ip.Unmap()
			if !isUsableLANAddr(ip) {
				continue
			}
			hostKey := normalizeMDNSDomainKey(rec.Hdr.Name)
			if hostKey != "" {
				hostToIPs[hostKey] = append(hostToIPs[hostKey], ip)
				if _, exists := hostKeyToDisplay[hostKey]; !exists {
					hostKeyToDisplay[hostKey] = normalizeMDNSDisplayDomain(rec.Hdr.Name)
				}
			}
		case *dns.AAAA:
			ip, ok := netip.AddrFromSlice(rec.AAAA)
			if !ok {
				continue
			}
			ip = ip.Unmap()
			if !isUsableLANAddr(ip) {
				continue
			}
			hostKey := normalizeMDNSDomainKey(rec.Hdr.Name)
			if hostKey != "" {
				hostToIPs[hostKey] = append(hostToIPs[hostKey], ip)
				if _, exists := hostKeyToDisplay[hostKey]; !exists {
					hostKeyToDisplay[hostKey] = normalizeMDNSDisplayDomain(rec.Hdr.Name)
				}
			}
		case *dns.PTR:
			qKey := normalizeMDNSDomainKey(rec.Hdr.Name)
			if revIP := parseReverseArpaIP(qKey); revIP.IsValid() {
				ptrHost := cleanHostname(rec.Ptr, revIP)
				if ptrHost != "" {
					ipToPTR[revIP] = ptrHost
				}

				continue
			}

			instKey, instDisplay, svcType := splitServiceInstance(rec.Ptr)
			if instKey != "" {
				pm := getSvcMeta(instKey)
				if cleanFN := sanitizeFriendlyMDNSInstance(instDisplay); cleanFN != "" {
					pm.friendlyName = cleanFN
				}
				if hint := deviceTypeFromMDNSService(svcType); hint != "" && pm.deviceType == "" {
					pm.deviceType = hint
				}
			}
		case *dns.SRV:
			instKey, instDisplay, svcType := splitServiceInstance(rec.Hdr.Name)
			targetKey := normalizeMDNSDomainKey(rec.Target)
			cleanFN := sanitizeFriendlyMDNSInstance(instDisplay)
			if instKey != "" {
				pm := getSvcMeta(instKey)
				if cleanFN != "" {
					pm.friendlyName = cleanFN
				}
				if targetKey != "" {
					pm.targetHost = targetKey
				}
				if hint := deviceTypeFromMDNSService(svcType); hint != "" && pm.deviceType == "" {
					pm.deviceType = hint
				}
			}
			if targetKey != "" {
				hm := getHostMeta(targetKey)
				if cleanFN != "" && hm.friendlyName == "" {
					hm.friendlyName = cleanFN
				}
				if hint := deviceTypeFromMDNSService(svcType); hint != "" && hm.deviceType == "" {
					hm.deviceType = hint
				}
			}
		case *dns.TXT:
			model, friendly, vendor, dType := parseMDNSTXTRecord(rec.Hdr.Name, rec.Txt)
			instKey, instDisplay, svcType := splitServiceInstance(rec.Hdr.Name)
			if hint := deviceTypeFromMDNSService(svcType); hint != "" && dType == "" {
				dType = hint
			}

			if instKey != "" {
				pm := getSvcMeta(instKey)
				if friendly != "" {
					pm.friendlyName = friendly
				} else if pm.friendlyName == "" {
					if cleanFN := sanitizeFriendlyMDNSInstance(instDisplay); cleanFN != "" {
						pm.friendlyName = cleanFN
					}
				}
				if model != "" {
					pm.model = model
				}
				if vendor != "" {
					pm.vendor = vendor
				}
				if dType != "" {
					pm.deviceType = dType
				}
			} else {
				hostKey := normalizeMDNSDomainKey(rec.Hdr.Name)
				if hostKey != "" {
					hm := getHostMeta(hostKey)
					if friendly != "" {
						hm.friendlyName = friendly
					}
					if model != "" {
						hm.model = model
					}
					if vendor != "" {
						hm.vendor = vendor
					}
					if dType != "" {
						hm.deviceType = dType
					}
				}
			}
		}
	}

	if len(hostToIPs) == 0 && len(ipToPTR) == 0 && len(svcMeta) == 0 && len(hostMeta) == 0 {
		return
	}

	expiry := now.Add(mdnsEntryTTL)

	m.mu.Lock()
	defer m.mu.Unlock()

	if len(m.byIP) > maxMDNSEntries {
		m.pruneExpiredLocked(now)
	}

	for instKey, pm := range svcMeta {
		cur := m.byInstance[instKey]
		if pm.friendlyName != "" {
			cur.friendlyName = pm.friendlyName
		}
		if pm.targetHost != "" {
			cur.targetHost = pm.targetHost
		}
		if pm.model != "" {
			cur.model = pm.model
		}
		if pm.vendor != "" {
			cur.vendor = pm.vendor
		}
		if pm.deviceType != "" {
			cur.deviceType = pm.deviceType
		}
		cur.expiresAt = expiry
		m.byInstance[instKey] = cur

		target := cur.targetHost
		if target != "" {
			hm := m.byHost[target]
			if cur.friendlyName != "" && hm.friendlyName == "" {
				hm.friendlyName = cur.friendlyName
			}
			if cur.model != "" {
				hm.model = cur.model
			}
			if cur.vendor != "" {
				hm.vendor = cur.vendor
			}
			if cur.deviceType != "" {
				hm.deviceType = cur.deviceType
			}
			hm.expiresAt = expiry
			m.byHost[target] = hm
		}
	}

	for hostKey, hm := range hostMeta {
		cur := m.byHost[hostKey]
		if hm.friendlyName != "" {
			cur.friendlyName = hm.friendlyName
		}
		if hm.model != "" {
			cur.model = hm.model
		}
		if hm.vendor != "" {
			cur.vendor = hm.vendor
		}
		if hm.deviceType != "" {
			cur.deviceType = hm.deviceType
		}
		cur.expiresAt = expiry
		m.byHost[hostKey] = cur
	}

	for hostKey, ips := range hostToIPs {
		display := hostKeyToDisplay[hostKey]
		if display == "" {
			display = hostKey
		}
		for _, ip := range ips {
			clean := cleanHostname(display, ip)
			cur := m.byIP[ip]
			if clean != "" {
				cur.hostname = clean
			}
			cur.hostKey = hostKey
			if hm, ok := m.byHost[hostKey]; ok {
				if hm.friendlyName != "" {
					cur.friendlyName = hm.friendlyName
				}
			}
			cur.expiresAt = expiry
			m.byIP[ip] = cur
		}
	}

	for ip, ptrName := range ipToPTR {
		cur := m.byIP[ip]
		cur.hostname = ptrName
		if cur.hostKey == "" && ptrName != "" {
			cur.hostKey = strings.ToLower(ptrName) + ".local"
		}
		cur.expiresAt = expiry
		m.byIP[ip] = cur
	}

	// If no explicit A/AAAA/PTR was present in the packet, attach service/TXT
	// hints for the sender IP when safe.
	if len(hostToIPs) == 0 && len(ipToPTR) == 0 && isUsableLANAddr(srcIP) && len(svcMeta) == 1 {
		for instKey, pm := range svcMeta {
			cur := m.byIP[srcIP]
			if cur.friendlyName == "" && pm.friendlyName != "" {
				cur.friendlyName = pm.friendlyName
			}
			if cur.instanceKey == "" {
				cur.instanceKey = instKey
			}
			cur.expiresAt = expiry
			m.byIP[srcIP] = cur
		}
	}
}

func (m *mdnsMonitor) pruneExpiredLocked(now time.Time) {
	for k, v := range m.byIP {
		if now.After(v.expiresAt) || len(m.byIP) > maxMDNSEntries {
			delete(m.byIP, k)
		}
	}
	for k, v := range m.byHost {
		if now.After(v.expiresAt) || len(m.byHost) > maxMDNSEntries {
			delete(m.byHost, k)
		}
	}
	for k, v := range m.byInstance {
		if now.After(v.expiresAt) || len(m.byInstance) > maxMDNSEntries {
			delete(m.byInstance, k)
		}
	}
}

// Lookup returns any discovered mDNS hostname, friendly name, model, vendor,
// or device-type hints for ip.
func (m *mdnsMonitor) Lookup(ip netip.Addr) (lanDiscoveryResult, bool) {
	if m == nil || !ip.IsValid() {
		return lanDiscoveryResult{}, false
	}
	ip = ip.Unmap()
	now := time.Now()

	m.mu.RLock()
	defer m.mu.RUnlock()

	rec, ok := m.byIP[ip]
	if !ok || now.After(rec.expiresAt) {
		return lanDiscoveryResult{}, false
	}

	res := lanDiscoveryResult{
		Host:   rec.hostname,
		Source: SourceMDNS,
	}

	var friendly, model, vendor, dType string
	friendly = rec.friendlyName

	hostKey := rec.hostKey
	if hostKey == "" && rec.hostname != "" {
		hostKey = strings.ToLower(rec.hostname) + ".local"
	}
	if hostKey != "" {
		if hm, hOK := m.byHost[hostKey]; hOK && !now.After(hm.expiresAt) {
			if friendly == "" {
				friendly = hm.friendlyName
			}
			model = hm.model
			vendor = hm.vendor
			dType = hm.deviceType
		}
	}

	lookupKeys := make([]string, 0, 2)
	if friendly != "" {
		lookupKeys = append(lookupKeys, strings.ToLower(friendly))
	}
	if rec.instanceKey != "" && rec.instanceKey != strings.ToLower(friendly) {
		lookupKeys = append(lookupKeys, rec.instanceKey)
	}
	for _, k := range lookupKeys {
		if im, iOK := m.byInstance[k]; iOK && !now.After(im.expiresAt) {
			if friendly == "" {
				friendly = im.friendlyName
			}
			if model == "" {
				model = im.model
			}
			if vendor == "" {
				vendor = im.vendor
			}
			if dType == "" {
				dType = im.deviceType
			}
		}
	}

	// Prefer friendly device name (e.g. "Living Room TV" or "iPhone của Quý")
	// when valid; otherwise keep the mDNS A/AAAA hostname.
	if cleanedFriendly := cleanHostname(friendly, ip); cleanedFriendly != "" {
		res.Host = cleanedFriendly
	}
	res.Model = model
	res.Vendor = vendor
	res.DeviceType = dType

	if res.Model != "" && res.Vendor == "" {
		res.Vendor = InferVendorFromName(res.Host, res.Model)
	}

	if res.Host == "" && res.Model == "" && res.Vendor == "" {
		return lanDiscoveryResult{}, false
	}

	return res, true
}

func isUsableLANAddr(ip netip.Addr) bool {
	return ip.IsValid() && !ip.IsUnspecified() && !ip.IsLoopback() && !ip.IsMulticast() && (ip.IsPrivate() || ip.IsLinkLocalUnicast())
}

func normalizeMDNSDomainKey(name string) string {
	name = strings.TrimSpace(strings.TrimSuffix(name, "."))
	return strings.ToLower(unescapeMDNSLabel(name))
}

func normalizeMDNSDisplayDomain(name string) string {
	return strings.TrimSpace(strings.TrimSuffix(unescapeMDNSLabel(name), "."))
}

// splitServiceInstance splits "<instance>._service._proto.local." into
// (lowercase instance key, original-case display name, lowercase service type).
func splitServiceInstance(fqdn string) (instKey, instDisplay, svcType string) {
	norm := strings.TrimSpace(strings.TrimSuffix(fqdn, "."))
	lower := strings.ToLower(norm)
	idx := strings.Index(lower, "._")
	if idx <= 0 {
		return "", "", ""
	}

	rawInst := norm[:idx]
	// Handle RAOP prefix "<MAC>@Device Name".
	if at := strings.IndexByte(rawInst, '@'); at >= 0 && at+1 < len(rawInst) {
		prefixHex := rawInst[:at]
		if len(prefixHex) == 12 {
			if _, err := hex.DecodeString(prefixHex); err == nil {
				rawInst = rawInst[at+1:]
			}
		}
	}

	instDisplay = strings.TrimSpace(unescapeMDNSLabel(rawInst))
	instKey = strings.ToLower(instDisplay)
	svcType = lower[idx+1:]

	return instKey, instDisplay, svcType
}

func sanitizeFriendlyMDNSInstance(inst string) string {
	s := strings.TrimSpace(unescapeMDNSLabel(inst))
	if s == "" {
		return ""
	}
	// Avoid random hex/UUID-like instance names from AirPlay/Cast.
	if isHexContainerID(s) || strings.HasPrefix(strings.ToLower(s), "chromecast-") {
		return ""
	}
	// Strip AirPrint / vendor MAC suffixes like "Canon MF645C [AABBCC]".
	if br := strings.LastIndex(s, " ["); br > 0 && strings.HasSuffix(s, "]") {
		s = strings.TrimSpace(s[:br])
	}

	return s
}

func parseMDNSTXTRecord(hdrName string, txts []string) (model, friendly, vendor, deviceType string) {
	_, _, svcType := splitServiceInstance(hdrName)
	for _, entry := range txts {
		eq := strings.IndexByte(entry, '=')
		if eq <= 0 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(entry[:eq]))
		v := strings.TrimSpace(unescapeMDNSLabel(entry[eq+1:]))
		if v == "" {
			continue
		}

		switch k {
		case "model", "rpmd", "am", "md":
			if friendlyModel, aType := ResolveAppleModel(v); friendlyModel != "" {
				model = friendlyModel
				vendor = "Apple"
				if aType != "" {
					deviceType = aType
				}
			} else if model == "" {
				model = v
			}
		case "fn":
			if friendly == "" {
				friendly = v
			}
		case "ty":
			// AirPrint model name (e.g. "Brother HL-L2375DW series").
			if model == "" {
				model = v
			}
		case "usb_mfg", "mfg", "manufacturer":
			if vendor == "" {
				vendor = v
			}
		}
	}

	if hint := deviceTypeFromMDNSService(svcType); hint != "" && deviceType == "" {
		deviceType = hint
	}
	if vendor == "" {
		vendor = InferVendorFromName(friendly, model)
	}

	return model, friendly, vendor, deviceType
}

func deviceTypeFromMDNSService(svcType string) string {
	s := strings.ToLower(svcType)
	switch {
	case strings.HasPrefix(s, "_googlecast.") || strings.HasPrefix(s, "_appletv"):
		return "tv"
	case strings.HasPrefix(s, "_ipp.") || strings.HasPrefix(s, "_ipps.") || strings.HasPrefix(s, "_printer.") || strings.HasPrefix(s, "_pdl-datastream."):
		return "printer"
	case strings.HasPrefix(s, "_hap."):
		return "iot"
	default:
		return ""
	}
}

// unescapeMDNSLabel decodes RFC 6763 / DNS presentation decimal escapes (\DDD)
// and backslash-escaped punctuation (such as "\032" -> " " and "\." -> ".").
func unescapeMDNSLabel(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}

	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			if i+3 < len(s) && s[i+1] >= '0' && s[i+1] <= '2' && s[i+2] >= '0' && s[i+2] <= '9' && s[i+3] >= '0' && s[i+3] <= '9' {
				if val, err := strconv.Atoi(s[i+1 : i+4]); err == nil && val <= 255 {
					out = append(out, byte(val))
					i += 3

					continue
				}
			}
			out = append(out, s[i+1])
			i++

			continue
		}
		out = append(out, s[i])
	}

	return string(out)
}

func parseReverseArpaIP(name string) netip.Addr {
	name = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
	if strings.HasSuffix(name, ".in-addr.arpa") {
		prefix := strings.TrimSuffix(name, ".in-addr.arpa")
		parts := strings.Split(prefix, ".")
		if len(parts) != 4 {
			return netip.Addr{}
		}
		var b [4]byte
		for i := range 4 {
			v, err := strconv.Atoi(parts[3-i])
			if err != nil || v < 0 || v > 255 {
				return netip.Addr{}
			}
			b[i] = byte(v)
		}

		return netip.AddrFrom4(b)
	}

	if strings.HasSuffix(name, ".ip6.arpa") {
		prefix := strings.TrimSuffix(name, ".ip6.arpa")
		parts := strings.Split(prefix, ".")
		if len(parts) != 32 {
			return netip.Addr{}
		}
		var raw [16]byte
		for i := range 16 {
			lo, err1 := strconv.ParseUint(parts[31-(2*i)], 16, 4)
			hi, err2 := strconv.ParseUint(parts[31-(2*i+1)], 16, 4)
			if err1 != nil || err2 != nil {
				return netip.Addr{}
			}
			raw[i] = byte(hi<<4 | lo)
		}

		return netip.AddrFrom16(raw)
	}

	return netip.Addr{}
}
