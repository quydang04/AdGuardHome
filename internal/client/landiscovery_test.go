package client

import (
	"encoding/binary"
	"net/netip"
	"testing"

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

	// Build minimal valid NBSTAT response containing one group entry and one
	// unique workstation entry.
	resp := make([]byte, 0, 128)
	hdr := make([]byte, 12)
	binary.BigEndian.PutUint16(hdr[0:2], 0x1337)
	binary.BigEndian.PutUint16(hdr[2:4], 0x8400)
	binary.BigEndian.PutUint16(hdr[6:8], 1) // 1 answer
	resp = append(resp, hdr...)
	// Answer name (encoded wildcard) + Type NBSTAT + Class IN + TTL + RDLENGTH
	resp = append(resp, query[12:46]...)
	rrMeta := make([]byte, 10)
	binary.BigEndian.PutUint16(rrMeta[0:2], 0x0021)
	binary.BigEndian.PutUint16(rrMeta[2:4], 0x0001)
	binary.BigEndian.PutUint32(rrMeta[4:8], 0)
	binary.BigEndian.PutUint16(rrMeta[8:10], 1+2*18)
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

	assert.Equal(t, "DESKTOP-VN01", parseNetBIOSStatusResponse(resp))
}
