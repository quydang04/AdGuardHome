package client

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
)

const lanProbeTimeout = 700 * time.Millisecond

type lanDiscoveryResult struct {
	Host       string
	MAC        net.HardwareAddr
	Vendor     string
	Model      string
	DeviceType string
	Source     Source
}

func (r lanDiscoveryResult) isEmpty() bool {
	return r.Host == "" && len(r.MAC) == 0 && r.Vendor == "" && r.Model == "" && r.DeviceType == ""
}

// discoverLANHost attempts fast parallel LAN name resolution for private client
// IP addresses using mDNS, NetBIOS NBSTAT (IPv4), router PTR, LLMNR, and OS
// resolver lookup, returning the highest-priority hostname found.
func discoverLANHost(ctx context.Context, ip netip.Addr) string {
	return discoverLANDevice(ctx, ip, nil).Host
}

// discoverLANDevice performs multi-protocol LAN device identification using passive
// mDNS/DNS-SD metadata combined with fast parallel active probes (mDNS PTR,
// NetBIOS NBSTAT name + MAC, default-gateway PTR, LLMNR PTR, and OS lookup).
func discoverLANDevice(ctx context.Context, ip netip.Addr, mon *mdnsMonitor) lanDiscoveryResult {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsLoopback() || !ip.IsPrivate() {
		return lanDiscoveryResult{}
	}

	var passive lanDiscoveryResult
	if mon != nil {
		if res, ok := mon.Lookup(ip); ok {
			passive = res
			passive.Host = cleanHostname(passive.Host, ip)
		}
	}

	needHost := passive.Host == ""
	needMAC := ip.Is4() && len(passive.MAC) == 0

	var (
		mdnsRes  string
		llmnrRes string
		nbRes    string
		nbMAC    net.HardwareAddr
		gwRes    string
		osRes    string
	)

	if needHost || needMAC {
		probeCtx, cancel := context.WithTimeout(ctx, lanProbeTimeout)
		defer cancel()

		var wg sync.WaitGroup

		if needMAC {
			wg.Add(1)
			go func() {
				defer wg.Done()
				nbRes, nbMAC = queryNetBIOSInfo(probeCtx, ip)
			}()
		}

		if needHost {
			wg.Add(1)
			go func() {
				defer wg.Done()
				mdnsRes = queryMDNSReverse(probeCtx, ip)
			}()

			wg.Add(1)
			go func() {
				defer wg.Done()
				llmnrRes = queryLLMNRReverse(probeCtx, ip)
			}()

			if ip.Is4() {
				wg.Add(1)
				go func() {
					defer wg.Done()
					gwRes = queryGatewayPTR(probeCtx, ip)
				}()
			}

			wg.Add(1)
			go func() {
				defer wg.Done()
				osRes = queryOSReverse(probeCtx, ip)
			}()
		}

		wg.Wait()
	}

	res := passive
	if len(nbMAC) > 0 && len(res.MAC) == 0 {
		res.MAC = nbMAC
	}

	type hostCandidate struct {
		host string
		src  Source
	}
	candidates := []hostCandidate{
		{host: passive.Host, src: SourceMDNS},
		{host: cleanHostname(mdnsRes, ip), src: SourceMDNS},
		{host: cleanHostname(nbRes, ip), src: SourceNetBIOS},
		{host: cleanHostname(gwRes, ip), src: SourceRDNS},
		{host: cleanHostname(llmnrRes, ip), src: SourceLLMNR},
		{host: cleanHostname(osRes, ip), src: SourceRDNS},
	}
	for _, c := range candidates {
		if c.host != "" {
			res.Host = c.host
			res.Source = c.src

			break
		}
	}

	if res.Vendor == "" && len(res.MAC) > 0 {
		if v, _ := LookupMACVendor(res.MAC); v != "" {
			res.Vendor = v
		}
	}
	if res.Vendor == "" {
		res.Vendor = InferVendorFromName(res.Host, res.Model)
	}
	res.DeviceType = InferDeviceTypeWithHints(res.Host, res.Vendor, res.Model, res.DeviceType)

	return res
}

var lanDomainSuffixes = []string{
	".localdomain",
	".home.arpa",
	".internal",
	".local",
	".lan",
	".home",
}

func cleanHostname(host string, ip netip.Addr) string {
	host = unescapeMDNSLabel(host)
	host = strings.TrimSpace(strings.TrimSuffix(host, "."))
	if host == "" {
		return ""
	}

	lower := strings.ToLower(host)
	for _, sfx := range lanDomainSuffixes {
		if strings.HasSuffix(lower, sfx) && len(host) > len(sfx) {
			host = strings.TrimSpace(strings.TrimSuffix(host[:len(host)-len(sfx)], "."))
			lower = strings.ToLower(host)

			break
		}
	}

	if host == "" {
		return ""
	}

	ipUnmapped := ip.Unmap()
	if ipUnmapped.IsValid() && lower == strings.ToLower(ipUnmapped.String()) {
		return ""
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return ""
	}

	switch lower {
	case "localhost", "localhost.localdomain", "unknown", "_gateway", "*", "?", "(null)", "none", "-":
		return ""
	}

	if strings.HasPrefix(lower, "unknown-") || strings.HasPrefix(lower, "unknown_") {
		return ""
	}

	if isHexContainerID(host) {
		return ""
	}

	if isAutoDashedIPHostname(lower, ipUnmapped) {
		return ""
	}

	return host
}

func isHexContainerID(s string) bool {
	if len(s) != 12 && len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex {
			return false
		}
	}

	return true
}

func isAutoDashedIPHostname(lower string, ip netip.Addr) bool {
	if ip.IsValid() && ip.Is4() {
		dashed := strings.ReplaceAll(ip.String(), ".", "-")
		if lower == dashed ||
			strings.HasSuffix(lower, "-"+dashed) ||
			strings.HasPrefix(lower, dashed+"-") {
			return true
		}
	}

	parts := strings.Split(lower, "-")
	if len(parts) == 4 {
		allOctets := true
		for _, p := range parts {
			n, err := strconv.Atoi(p)
			if err != nil || n < 0 || n > 255 {
				allOctets = false

				break
			}
		}
		if allOctets {
			return true
		}
	}

	return false
}

// buildMDNSReverseQuery builds a standard mDNS unicast/multicast PTR query for
// ip's reverse arpa name.
func buildMDNSReverseQuery(ip netip.Addr) ([]byte, error) {
	rev, err := dns.ReverseAddr(ip.String())
	if err != nil {
		return nil, err
	}

	m := &dns.Msg{
		MsgHdr: dns.MsgHdr{
			Id: 0,
		},
		Question: []dns.Question{{
			Name:  rev,
			Qtype: dns.TypePTR,
			// Request unicast response (QU bit) so replies reach ephemeral sockets
			// per RFC 6762 §5.4.
			Qclass: dns.ClassINET | 0x8000,
		}},
	}

	return m.Pack()
}

// parseMDNSReverseResponse extracts the PTR target hostname from a raw DNS/mDNS
// response packet.
func parseMDNSReverseResponse(pkt []byte) string {
	var msg dns.Msg
	if err := msg.Unpack(pkt); err != nil {
		return ""
	}

	for _, rr := range msg.Answer {
		if ptr, ok := rr.(*dns.PTR); ok {
			return strings.TrimSuffix(unescapeMDNSLabel(ptr.Ptr), ".")
		}
	}

	return ""
}

func queryMDNSReverse(ctx context.Context, ip netip.Addr) string {
	payload, err := buildMDNSReverseQuery(ip)
	if err != nil {
		return ""
	}

	dstAddr := "224.0.0.251:5353"
	network := "udp4"
	if ip.Is6() {
		dstAddr = "[ff02::fb]:5353"
		network = "udp6"
	}

	raddr, err := net.ResolveUDPAddr(network, dstAddr)
	if err != nil {
		return ""
	}

	var lc net.ListenConfig
	pc, err := lc.ListenPacket(ctx, network, ":0")
	if err != nil {
		return ""
	}
	defer pc.Close()

	if dl, ok := ctx.Deadline(); ok {
		_ = pc.SetDeadline(dl)
	}

	if _, err = pc.WriteTo(payload, raddr); err != nil {
		// Fall through to try unicast mDNS directly to the client IP.
	}

	if uaddr, uErr := net.ResolveUDPAddr(network, net.JoinHostPort(ip.String(), "5353")); uErr == nil {
		_, _ = pc.WriteTo(payload, uaddr)
	}

	buf := make([]byte, 1500)
	for {
		n, _, err := pc.ReadFrom(buf)
		if err != nil {
			return ""
		}

		if host := parseMDNSReverseResponse(buf[:n]); host != "" {
			return host
		}
	}
}

// buildNetBIOSStatusQuery constructs a 50-byte NetBIOS Node Status (NBSTAT)
// wildcard query packet.
func buildNetBIOSStatusQuery(txID uint16) []byte {
	pkt := make([]byte, 50)
	binary.BigEndian.PutUint16(pkt[0:2], txID)
	// Questions = 1
	binary.BigEndian.PutUint16(pkt[4:6], 1)
	// Encoded wildcard name "*" ("CKAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA")
	pkt[12] = 32
	pkt[13] = 'C'
	pkt[14] = 'K'
	for i := 15; i < 45; i++ {
		pkt[i] = 'A'
	}
	pkt[45] = 0
	// Type NBSTAT (0x0021), Class IN (0x0001)
	binary.BigEndian.PutUint16(pkt[46:48], 0x0021)
	binary.BigEndian.PutUint16(pkt[48:50], 0x0001)

	return pkt
}

// parseNetBIOSStatusResponse extracts the unique workstation/host NetBIOS name
// from an NBSTAT response packet.
func parseNetBIOSStatusResponse(pkt []byte) string {
	name, _ := parseNetBIOSStatusResponseWithMAC(pkt)

	return name
}

// parseNetBIOSStatusResponseWithMAC extracts the unique workstation/host
// NetBIOS name and the 6-byte hardware MAC address (Unit ID) from an NBSTAT
// response packet.
func parseNetBIOSStatusResponseWithMAC(pkt []byte) (name string, mac net.HardwareAddr) {
	// Need at least header + query name or answer section.
	if len(pkt) < 57 {
		return "", nil
	}

	pos := 12
	qdCount := int(binary.BigEndian.Uint16(pkt[4:6]))
	for range qdCount {
		var ok bool
		pos, ok = skipDNSName(pkt, pos)
		if !ok || pos+4 > len(pkt) {
			return "", nil
		}
		pos += 4
	}

	anCount := int(binary.BigEndian.Uint16(pkt[6:8]))
	if anCount == 0 {
		return "", nil
	}

	var ok bool
	pos, ok = skipDNSName(pkt, pos)
	if !ok || pos+10 > len(pkt) {
		return "", nil
	}

	rrType := binary.BigEndian.Uint16(pkt[pos : pos+2])
	rdLen := int(binary.BigEndian.Uint16(pkt[pos+8 : pos+10]))
	pos += 10
	if rrType != 0x0021 || rdLen < 1 || pos+rdLen > len(pkt) {
		return "", nil
	}

	numNames := int(pkt[pos])
	pos++

	var primary, fallback string
	parsedNames := 0
	for i := range numNames {
		off := pos + i*18
		if off+18 > len(pkt) {
			break
		}
		parsedNames++

		rawName := strings.TrimRight(string(pkt[off:off+15]), " \x00")
		suffix := pkt[off+15]
		flags := binary.BigEndian.Uint16(pkt[off+16 : off+18])
		isGroup := flags&0x8000 != 0
		if isGroup || !isCleanNetBIOSName(rawName) {
			continue
		}

		if suffix == 0x00 && primary == "" {
			primary = rawName
		} else if suffix == 0x20 && fallback == "" {
			fallback = rawName
		}
	}

	unitIDOff := pos + parsedNames*18
	if parsedNames == numNames && unitIDOff+6 <= len(pkt) {
		cand := net.HardwareAddr(pkt[unitIDOff : unitIDOff+6])
		allZero := true
		for _, b := range cand {
			if b != 0 {
				allZero = false

				break
			}
		}
		// Reject all-zero or multicast MACs.
		if !allZero && cand[0]&0x01 == 0 {
			mac = make(net.HardwareAddr, 6)
			copy(mac, cand)
		}
	}

	if primary != "" {
		return primary, mac
	}

	return fallback, mac
}

func skipDNSName(pkt []byte, pos int) (int, bool) {
	for pos < len(pkt) {
		l := int(pkt[pos])
		if l == 0 {
			return pos + 1, true
		}
		if l&0xC0 == 0xC0 {
			if pos+2 > len(pkt) {
				return 0, false
			}

			return pos + 2, true
		}
		pos += 1 + l
	}

	return 0, false
}

func isCleanNetBIOSName(name string) bool {
	if name == "" || strings.HasPrefix(name, "__") || strings.Contains(name, "~") {
		return false
	}

	for i := 0; i < len(name); i++ {
		c := name[i]
		if c < 0x20 || c > 0x7E {
			return false
		}
	}

	return true
}

func queryNetBIOSName(ctx context.Context, ip netip.Addr) string {
	name, _ := queryNetBIOSInfo(ctx, ip)

	return name
}

func queryNetBIOSInfo(ctx context.Context, ip netip.Addr) (string, net.HardwareAddr) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "udp4", net.JoinHostPort(ip.String(), "137"))
	if err != nil {
		return "", nil
	}
	defer conn.Close()

	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}

	if _, err = conn.Write(buildNetBIOSStatusQuery(0x1337)); err != nil {
		return "", nil
	}

	buf := make([]byte, 1024)
	n, err := conn.Read(buf)
	if err != nil {
		return "", nil
	}

	return parseNetBIOSStatusResponseWithMAC(buf[:n])
}

func queryLLMNRReverse(ctx context.Context, ip netip.Addr) string {
	rev, err := dns.ReverseAddr(ip.String())
	if err != nil {
		return ""
	}

	m := &dns.Msg{
		MsgHdr: dns.MsgHdr{
			Id: dns.Id(),
		},
		Question: []dns.Question{{
			Name:   rev,
			Qtype:  dns.TypePTR,
			Qclass: dns.ClassINET,
		}},
	}
	payload, err := m.Pack()
	if err != nil {
		return ""
	}

	dstAddr := "224.0.0.252:5355"
	network := "udp4"
	if ip.Is6() {
		dstAddr = "[ff02::1:3]:5355"
		network = "udp6"
	}

	raddr, err := net.ResolveUDPAddr(network, dstAddr)
	if err != nil {
		return ""
	}

	var lc net.ListenConfig
	pc, err := lc.ListenPacket(ctx, network, ":0")
	if err != nil {
		return ""
	}
	defer pc.Close()

	if dl, ok := ctx.Deadline(); ok {
		_ = pc.SetDeadline(dl)
	}

	_, _ = pc.WriteTo(payload, raddr)
	if uaddr, uErr := net.ResolveUDPAddr(network, net.JoinHostPort(ip.String(), "5355")); uErr == nil {
		_, _ = pc.WriteTo(payload, uaddr)
	}

	buf := make([]byte, 1500)
	for {
		n, _, err := pc.ReadFrom(buf)
		if err != nil {
			return ""
		}

		if host := parseMDNSReverseResponse(buf[:n]); host != "" {
			return host
		}
	}
}

var (
	gwCacheMu        sync.Mutex
	gwCacheIP        netip.Addr
	gwCacheExpiresAt time.Time
)

func defaultGatewayIPv4() netip.Addr {
	gwCacheMu.Lock()
	defer gwCacheMu.Unlock()

	now := time.Now()
	if now.Before(gwCacheExpiresAt) {
		return gwCacheIP
	}

	gw := readDefaultGatewayFromProcRoute()
	if gw.IsValid() && (gw.IsLoopback() || isLocalInterfaceIP(gw)) {
		gw = netip.Addr{}
	}

	gwCacheIP = gw
	gwCacheExpiresAt = now.Add(30 * time.Second)

	return gw
}

func readDefaultGatewayFromProcRoute() netip.Addr {
	f, err := os.Open("/proc/net/route")
	if err != nil {
		return netip.Addr{}
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	// Skip header row.
	if !sc.Scan() {
		return netip.Addr{}
	}

	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 3 {
			continue
		}
		if fields[1] != "00000000" {
			continue
		}
		raw, decErr := hex.DecodeString(fields[2])
		if decErr != nil || len(raw) != 4 {
			continue
		}
		// /proc/net/route encodes IPv4 addresses in host byte order (little-endian
		// on x86/arm64 Linux); try native uint32 decode matching host order.
		u32, parseErr := strconv.ParseUint(fields[2], 16, 32)
		if parseErr != nil {
			continue
		}
		var b [4]byte
		binary.NativeEndian.PutUint32(b[:], uint32(u32))
		addr := netip.AddrFrom4(b)
		if !addr.IsUnspecified() && !addr.IsLoopback() && addr.IsPrivate() {
			return addr
		}
	}

	return netip.Addr{}
}

func isLocalInterfaceIP(target netip.Addr) bool {
	ifaces, err := net.Interfaces()
	if err != nil {
		return false
	}
	for _, iface := range ifaces {
		addrs, addrErr := iface.Addrs()
		if addrErr != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			addr, ok := netip.AddrFromSlice(ipNet.IP)
			if ok && addr.Unmap() == target.Unmap() {
				return true
			}
		}
	}

	return false
}

// queryGatewayPTR sends a single UDP PTR query directly to the LAN default
// gateway (commonly the ISP router running DHCP+DNS) to discover DHCP client
// hostnames even when UsePrivateRDNS is disabled.
func queryGatewayPTR(ctx context.Context, ip netip.Addr) string {
	gw := defaultGatewayIPv4()
	if !gw.IsValid() || gw == ip.Unmap() {
		return ""
	}

	rev, err := dns.ReverseAddr(ip.String())
	if err != nil {
		return ""
	}

	req := &dns.Msg{
		MsgHdr: dns.MsgHdr{
			Id:               dns.Id(),
			RecursionDesired: true,
		},
		Question: []dns.Question{{
			Name:   rev,
			Qtype:  dns.TypePTR,
			Qclass: dns.ClassINET,
		}},
	}

	cli := &dns.Client{
		Net: "udp",
	}
	resp, _, err := cli.ExchangeContext(ctx, req, net.JoinHostPort(gw.String(), "53"))
	if err != nil || resp == nil {
		return ""
	}

	for _, ans := range resp.Answer {
		if ptr, ok := ans.(*dns.PTR); ok {
			if cleaned := cleanHostname(ptr.Ptr, ip); cleaned != "" {
				return cleaned
			}
		}
	}

	return ""
}

func queryOSReverse(ctx context.Context, ip netip.Addr) string {
	names, err := net.DefaultResolver.LookupAddr(ctx, ip.String())
	if err != nil || len(names) == 0 {
		return ""
	}

	return cleanHostname(names[0], ip)
}
