package client

import (
	"encoding/binary"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMDNSReverseCodec(t *testing.T) {
	t.Parallel()

	ip := netip.MustParseAddr("192.168.1.42")
	pkt, err := buildMDNSReverseQuery(ip)
	require.NoError(t, err)

	var req dns.Msg
	require.NoError(t, req.Unpack(pkt))
	require.Len(t, req.Question, 1)
	assert.Equal(t, "42.1.168.192.in-addr.arpa.", req.Question[0].Name)
	assert.Equal(t, dns.TypePTR, req.Question[0].Qtype)
	assert.Equal(t, uint16(dns.ClassINET|0x8000), req.Question[0].Qclass)

	resp := &dns.Msg{
		MsgHdr: dns.MsgHdr{
			Id:       req.Id,
			Response: true,
		},
		Question: req.Question,
		Answer: []dns.RR{
			&dns.PTR{
				Hdr: dns.RR_Header{
					Name:   req.Question[0].Name,
					Rrtype: dns.TypePTR,
					Class:  dns.ClassINET,
					Ttl:    120,
				},
				Ptr: "iPhone-cua-Quy.local.",
			},
		},
	}

	rawResp, err := resp.Pack()
	require.NoError(t, err)
	assert.Equal(t, "iPhone-cua-Quy.local", parseMDNSReverseResponse(rawResp))
}

func TestNetBIOSStatusCodec(t *testing.T) {
	t.Parallel()

	query := buildNetBIOSStatusQuery(0x1337)
	require.Len(t, query, 50)
	assert.Equal(t, uint16(0x1337), binary.BigEndian.Uint16(query[0:2]))
	assert.Equal(t, uint16(0x0021), binary.BigEndian.Uint16(query[46:48]))

	buildNBSTAT := func(unitMAC [6]byte) []byte {
		resp := make([]byte, 0, 128)
		hdr := make([]byte, 12)
		binary.BigEndian.PutUint16(hdr[0:2], 0x1337)
		binary.BigEndian.PutUint16(hdr[2:4], 0x8400)
		binary.BigEndian.PutUint16(hdr[6:8], 1) // 1 answer
		resp = append(resp, hdr...)
		resp = append(resp, query[12:46]...)
		rrMeta := make([]byte, 10)
		binary.BigEndian.PutUint16(rrMeta[0:2], 0x0021)
		binary.BigEndian.PutUint16(rrMeta[2:4], 0x0001)
		binary.BigEndian.PutUint32(rrMeta[4:8], 0)
		binary.BigEndian.PutUint16(rrMeta[8:10], 1+2*18+6)
		resp = append(resp, rrMeta...)
		resp = append(resp, 2) // NUM_NAMES

		// Entry 1: WORKGROUP <00> (group bit set -> ignored)
		entry1 := make([]byte, 18)
		copy(entry1[:15], "WORKGROUP      ")
		entry1[15] = 0x00
		binary.BigEndian.PutUint16(entry1[16:18], 0x8400)
		resp = append(resp, entry1...)

		// Entry 2: DESKTOP-VN01 <00> (unique -> chosen)
		entry2 := make([]byte, 18)
		copy(entry2[:15], "DESKTOP-VN01   ")
		entry2[15] = 0x00
		binary.BigEndian.PutUint16(entry2[16:18], 0x0400)
		resp = append(resp, entry2...)

		resp = append(resp, unitMAC[:]...)

		return resp
	}

	t.Run("with_valid_mac", func(t *testing.T) {
		t.Parallel()

		raw := buildNBSTAT([6]byte{0xD8, 0x3A, 0xDD, 0x11, 0x22, 0x33})
		assert.Equal(t, "DESKTOP-VN01", parseNetBIOSStatusResponse(raw))

		name, mac := parseNetBIOSStatusResponseWithMAC(raw)
		assert.Equal(t, "DESKTOP-VN01", name)
		assert.Equal(t, net.HardwareAddr{0xD8, 0x3A, 0xDD, 0x11, 0x22, 0x33}, mac)
	})

	t.Run("zero_mac_ignored", func(t *testing.T) {
		t.Parallel()

		raw := buildNBSTAT([6]byte{})
		name, mac := parseNetBIOSStatusResponseWithMAC(raw)
		assert.Equal(t, "DESKTOP-VN01", name)
		assert.Nil(t, mac)
	})
}

func TestMDNSMonitorDNSSDCorrelation(t *testing.T) {
	t.Parallel()

	mon := &mdnsMonitor{
		byIP:       make(map[netip.Addr]mdnsIPRecord),
		byHost:     make(map[string]mdnsMetaRecord),
		byInstance: make(map[string]mdnsMetaRecord),
	}

	now := time.Now()
	ipPhone := netip.MustParseAddr("192.168.1.50")

	// Simulate an Apple iPhone announcing _device-info TXT with model + RFC 6763
	// escaped friendly name in SRV + A record.
	pkt1 := &dns.Msg{
		MsgHdr: dns.MsgHdr{Response: true},
		Answer: []dns.RR{
			&dns.SRV{
				Hdr: dns.RR_Header{
					Name:   `iPhone\032of\032Quy._companion-link._tcp.local.`,
					Rrtype: dns.TypeSRV,
					Class:  dns.ClassINET,
					Ttl:    120,
				},
				Port:   49152,
				Target: "iPhone-Quy.local.",
			},
			&dns.TXT{
				Hdr: dns.RR_Header{
					Name:   `iPhone\032of\032Quy._device-info._tcp.local.`,
					Rrtype: dns.TypeTXT,
					Class:  dns.ClassINET,
					Ttl:    120,
				},
				Txt: []string{"model=iPhone16,2"},
			},
			&dns.A{
				Hdr: dns.RR_Header{
					Name:   "iPhone-Quy.local.",
					Rrtype: dns.TypeA,
					Class:  dns.ClassINET,
					Ttl:    120,
				},
				A: net.ParseIP("192.168.1.50").To4(),
			},
		},
	}
	raw1, err := pkt1.Pack()
	require.NoError(t, err)
	mon.processPacket(raw1, ipPhone, now)

	res, ok := mon.Lookup(ipPhone)
	require.True(t, ok)
	assert.Equal(t, "iPhone of Quy", res.Host)
	assert.Equal(t, "iPhone 15 Pro Max", res.Model)
	assert.Equal(t, "Apple", res.Vendor)
	assert.Equal(t, "phone", res.DeviceType)
	assert.Equal(t, SourceMDNS, res.Source)

	// Simulate Chromecast announcing fn/md in _googlecast._tcp.local.
	ipCast := netip.MustParseAddr("192.168.1.80")
	pkt2 := &dns.Msg{
		MsgHdr: dns.MsgHdr{Response: true},
		Answer: []dns.RR{
			&dns.SRV{
				Hdr: dns.RR_Header{
					Name:   "Chromecast-deadbeef01._googlecast._tcp.local.",
					Rrtype: dns.TypeSRV,
					Class:  dns.ClassINET,
					Ttl:    120,
				},
				Port:   8009,
				Target: "deadbeef01.local.",
			},
			&dns.TXT{
				Hdr: dns.RR_Header{
					Name:   "Chromecast-deadbeef01._googlecast._tcp.local.",
					Rrtype: dns.TypeTXT,
					Class:  dns.ClassINET,
					Ttl:    120,
				},
				Txt: []string{"fn=Living Room TV", "md=Chromecast"},
			},
			&dns.A{
				Hdr: dns.RR_Header{
					Name:   "deadbeef01.local.",
					Rrtype: dns.TypeA,
					Class:  dns.ClassINET,
					Ttl:    120,
				},
				A: net.ParseIP("192.168.1.80").To4(),
			},
		},
	}
	raw2, err := pkt2.Pack()
	require.NoError(t, err)
	mon.processPacket(raw2, ipCast, now)

	castRes, ok := mon.Lookup(ipCast)
	require.True(t, ok)
	assert.Equal(t, "Living Room TV", castRes.Host)
	assert.Equal(t, "Chromecast", castRes.Model)
	assert.Equal(t, "Google", castRes.Vendor)
	assert.Equal(t, "tv", castRes.DeviceType)

	// Simulate AirPrint printer announcing ty and usb_MFG in _ipp._tcp.local.
	ipPrint := netip.MustParseAddr("192.168.1.90")
	pkt3 := &dns.Msg{
		MsgHdr: dns.MsgHdr{Response: true},
		Answer: []dns.RR{
			&dns.SRV{
				Hdr: dns.RR_Header{
					Name:   "Brother\\032HL-L2375DW\\032[3c2af4]._ipp._tcp.local.",
					Rrtype: dns.TypeSRV,
					Class:  dns.ClassINET,
					Ttl:    120,
				},
				Port:   631,
				Target: "BRW3C2AF4112233.local.",
			},
			&dns.TXT{
				Hdr: dns.RR_Header{
					Name:   "Brother\\032HL-L2375DW\\032[3c2af4]._ipp._tcp.local.",
					Rrtype: dns.TypeTXT,
					Class:  dns.ClassINET,
					Ttl:    120,
				},
				Txt: []string{"ty=Brother HL-L2375DW series", "usb_MFG=Brother"},
			},
			&dns.A{
				Hdr: dns.RR_Header{
					Name:   "BRW3C2AF4112233.local.",
					Rrtype: dns.TypeA,
					Class:  dns.ClassINET,
					Ttl:    120,
				},
				A: net.ParseIP("192.168.1.90").To4(),
			},
		},
	}
	raw3, err := pkt3.Pack()
	require.NoError(t, err)
	mon.processPacket(raw3, ipPrint, now)

	printRes, ok := mon.Lookup(ipPrint)
	require.True(t, ok)
	assert.Equal(t, "Brother HL-L2375DW", printRes.Host)
	assert.Equal(t, "Brother HL-L2375DW series", printRes.Model)
	assert.Equal(t, "Brother", printRes.Vendor)
	assert.Equal(t, "printer", printRes.DeviceType)
}

func TestCleanHostname(t *testing.T) {
	t.Parallel()

	ip := netip.MustParseAddr("192.168.1.25")
	assert.Equal(t, "MacBook-Pro", cleanHostname("MacBook-Pro.local.", ip))
	assert.Equal(t, "Synology-NAS", cleanHostname("Synology-NAS.lan", ip))
	assert.Equal(t, "Office PC", cleanHostname(`Office\032PC.home.arpa.`, ip))

	// Reject garbage hostnames (container hex IDs, dashed IPs, _gateway, localhost).
	assert.Equal(t, "", cleanHostname("a1b2c3d4e5f6", ip))
	assert.Equal(t, "", cleanHostname("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", ip))
	assert.Equal(t, "", cleanHostname("192-168-1-25", ip))
	assert.Equal(t, "", cleanHostname("host-192-168-1-25.lan", ip))
	assert.Equal(t, "", cleanHostname("localhost", ip))
	assert.Equal(t, "", cleanHostname("_gateway", ip))
	assert.Equal(t, "", cleanHostname("unknown-device", ip))
	assert.Equal(t, "", cleanHostname("192.168.1.25", ip))
}
