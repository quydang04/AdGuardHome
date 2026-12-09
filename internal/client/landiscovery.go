package client

import (
	"cmp"
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
)

const lanProbeTimeout = 700 * time.Millisecond

// discoverLANHost attempts fast parallel LAN name resolution for private client
// IP addresses using mDNS reverse PTR, NetBIOS NBSTAT (IPv4), and OS resolver
// lookup, returning the highest-priority hostname found.
func discoverLANHost(ctx context.Context, ip netip.Addr) string {
	if !ip.IsValid() || ip.IsLoopback() || !ip.IsPrivate() {
		return ""
	}

	probeCtx, cancel := context.WithTimeout(ctx, lanProbeTimeout)
	defer cancel()

	var (
		wg       sync.WaitGroup
		mdnsRes  string
		llmnrRes string
		nbRes    string
		osRes    string
	)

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
			nbRes = queryNetBIOSName(probeCtx, ip)
		}()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		osRes = queryOSReverse(probeCtx, ip)
	}()

	wg.Wait()

	return cleanHostname(cmp.Or(mdnsRes, nbRes, llmnrRes, osRes), ip)
}

func cleanHostname(host string, ip netip.Addr) string {
	host = strings.TrimSpace(strings.TrimSuffix(host, "."))
	if host == "" || host == ip.String() {
		return ""
	}

	return host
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
			return strings.TrimSuffix(ptr.Ptr, ".")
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
	// Need at least header + query name or answer section.
	if len(pkt) < 57 {
		return ""
	}

	pos := 12
	qdCount := int(binary.BigEndian.Uint16(pkt[4:6]))
	for range qdCount {
		var ok bool
		pos, ok = skipDNSName(pkt, pos)
		if !ok || pos+4 > len(pkt) {
			return ""
		}
		pos += 4
	}

	anCount := int(binary.BigEndian.Uint16(pkt[6:8]))
	if anCount == 0 {
		return ""
	}

	var ok bool
	pos, ok = skipDNSName(pkt, pos)
	if !ok || pos+10 > len(pkt) {
		return ""
	}

	rrType := binary.BigEndian.Uint16(pkt[pos : pos+2])
	rdLen := int(binary.BigEndian.Uint16(pkt[pos+8 : pos+10]))
	pos += 10
	if rrType != 0x0021 || rdLen < 1 || pos+rdLen > len(pkt) {
		return ""
	}

	numNames := int(pkt[pos])
	pos++

	var fallback string
	for i := range numNames {
		off := pos + i*18
		if off+18 > len(pkt) {
			break
		}

		rawName := strings.TrimRight(string(pkt[off:off+15]), " \x00")
		suffix := pkt[off+15]
		flags := binary.BigEndian.Uint16(pkt[off+16 : off+18])
		isGroup := flags&0x8000 != 0
		if isGroup || !isCleanNetBIOSName(rawName) {
			continue
		}

		if suffix == 0x00 {
			return rawName
		}
		if fallback == "" && suffix == 0x20 {
			fallback = rawName
		}
	}

	return fallback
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
	var d net.Dialer
	conn, err := d.DialContext(ctx, "udp4", net.JoinHostPort(ip.String(), "137"))
	if err != nil {
		return ""
	}
	defer conn.Close()

	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}

	if _, err = conn.Write(buildNetBIOSStatusQuery(0x1337)); err != nil {
		return ""
	}

	buf := make([]byte, 1024)
	n, err := conn.Read(buf)
	if err != nil {
		return ""
	}

	return parseNetBIOSStatusResponse(buf[:n])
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

func queryOSReverse(ctx context.Context, ip netip.Addr) string {
	names, err := net.DefaultResolver.LookupAddr(ctx, ip.String())
	if err != nil || len(names) == 0 {
		return ""
	}

	return cleanHostname(names[0], ip)
}
