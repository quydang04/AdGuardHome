//go:build linux

package arpdb

import (
	"context"
	"io/fs"
	"net"
	"net/netip"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/AdguardTeam/AdGuardHome/internal/agh"
	"github.com/AdguardTeam/golibs/logutil/slogutil"
	"github.com/AdguardTeam/golibs/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const arpAOutputWrt = `
IP address    HW type     Flags       HW address            Mask     Device
1.2.3.4.5     0x1         0x2         aa:bb:cc:dd:ee:ff     *        wan
1.2.3.4       0x1         0x2         12:34:56:78:910       *        wan
192.168.1.2   0x1         0x2         ab:cd:ef:ab:cd:ef     *        wan
::ffff:ffff   0x1         0x2         ef:cd:ab:ef:cd:ab     *        wan`

const arpAOutput = `
invalid.mac (1.2.3.4) at 12:34:56:78:910 on el0 ifscope [ethernet]
invalid.ip  (1.2.3.4.5) at ab:cd:ef:ab:cd:12 on ek0 ifscope [ethernet]
invalid.fmt 1 at 12:cd:ef:ab:cd:ef on er0 ifscope [ethernet]
? (192.168.1.2) at ab:cd:ef:ab:cd:ef on en0 ifscope [ethernet]
? (::ffff:ffff) at ef:cd:ab:ef:cd:ab on em0 expires in 100 seconds [ethernet]`

const ipNeighOutput = `
1.2.3.4.5 dev enp0s3 lladdr aa:bb:cc:dd:ee:ff DELAY
1.2.3.4 dev enp0s3 lladdr 12:34:56:78:910 DELAY
192.168.1.2 dev enp0s3 lladdr ab:cd:ef:ab:cd:ef DELAY
::ffff:ffff dev enp0s3 lladdr ef:cd:ab:ef:cd:ab router STALE`

var wantNeighs = []Neighbor{{
	IP:  netip.MustParseAddr("192.168.1.2"),
	MAC: net.HardwareAddr{0xAB, 0xCD, 0xEF, 0xAB, 0xCD, 0xEF},
}, {
	IP:  netip.MustParseAddr("::ffff:ffff"),
	MAC: net.HardwareAddr{0xEF, 0xCD, 0xAB, 0xEF, 0xCD, 0xAB},
}}

func TestFSysARPDB(t *testing.T) {
	require.NoError(t, fstest.TestFS(testdata, "proc_net_arp"))

	a := &fsysARPDB{
		ns: &neighs{
			mu: &sync.RWMutex{},
			ns: make([]Neighbor, 0),
		},
		fsys:     testdata,
		filename: "proc_net_arp",
	}

	err := a.Refresh(testutil.ContextWithTimeout(t, testTimeout))
	require.NoError(t, err)

	ns := a.Neighbors()
	assert.Equal(t, wantNeighs, ns)
}

func TestCmdARPDB_linux(t *testing.T) {
	t.Run("wrt", func(t *testing.T) {
		a := &cmdARPDB{
			logger:  slogutil.NewDiscardLogger(),
			cmdCons: agh.NewCommandConstructor("arp -a", 0, arpAOutputWrt, nil),
			parse:   parseArpAWrt,
			cmd:     "arp",
			args:    []string{"-a"},
			ns: &neighs{
				mu: &sync.RWMutex{},
				ns: make([]Neighbor, 0),
			},
		}

		err := a.Refresh(testutil.ContextWithTimeout(t, testTimeout))
		require.NoError(t, err)

		assert.Equal(t, wantNeighs, a.Neighbors())
	})

	t.Run("ip_neigh", func(t *testing.T) {
		a := &cmdARPDB{
			logger:  slogutil.NewDiscardLogger(),
			cmdCons: agh.NewCommandConstructor("ip neigh", 0, ipNeighOutput, nil),
			parse:   parseIPNeigh,
			cmd:     "ip",
			args:    []string{"neigh"},
			ns: &neighs{
				mu: &sync.RWMutex{},
				ns: make([]Neighbor, 0),
			},
		}
		err := a.Refresh(testutil.ContextWithTimeout(t, testTimeout))
		require.NoError(t, err)

		assert.Equal(t, wantNeighs, a.Neighbors())
	})

	t.Run("ip_neigh_edge_cases", func(t *testing.T) {
		output := `
192.168.1.10 dev eth0 lladdr aa:bb:cc:dd:ee:01 REACHABLE
192.168.1.11 dev eth0 FAILED
192.168.1.12 dev eth0 INCOMPLETE
192.168.1.13 dev eth0 lladdr 00:00:00:00:00:00 STALE
fe80::1 dev eth0 lladdr aa:bb:cc:dd:ee:02 router REACHABLE`

		a := &cmdARPDB{
			logger:  slogutil.NewDiscardLogger(),
			cmdCons: agh.NewCommandConstructor("ip neigh", 0, output, nil),
			parse:   parseIPNeigh,
			cmd:     "ip",
			args:    []string{"neigh"},
			ns: &neighs{
				mu: &sync.RWMutex{},
				ns: make([]Neighbor, 0),
			},
		}

		err := a.Refresh(testutil.ContextWithTimeout(t, testTimeout))
		require.NoError(t, err)

		assert.Equal(t, []Neighbor{{
			IP:  netip.MustParseAddr("192.168.1.10"),
			MAC: net.HardwareAddr{0xAA, 0xBB, 0xCC, 0xDD, 0xEE, 0x01},
		}, {
			IP:  netip.MustParseAddr("fe80::1"),
			MAC: net.HardwareAddr{0xAA, 0xBB, 0xCC, 0xDD, 0xEE, 0x02},
		}}, a.Neighbors())
	})
}

func TestMergingARPDB(t *testing.T) {
	ip4 := netip.MustParseAddr("192.168.1.10")
	ip6 := netip.MustParseAddr("fe80::1234")
	mac4 := net.HardwareAddr{0x00, 0x11, 0x22, 0x33, 0x44, 0x55}
	mac6 := net.HardwareAddr{0x00, 0x11, 0x22, 0x33, 0x44, 0x66}

	procDB := &TestARPDB{
		OnRefresh: func(_ context.Context) error { return nil },
		OnNeighbors: func() []Neighbor {
			return []Neighbor{{IP: ip4, MAC: mac4}}
		},
	}
	ipNeighDB := &TestARPDB{
		OnRefresh: func(_ context.Context) error { return nil },
		OnNeighbors: func() []Neighbor {
			return []Neighbor{
				{Name: "my-nas", IP: ip4, MAC: mac4},
				{IP: ip6, MAC: mac6},
			}
		},
	}
	missingHostDB := &TestARPDB{
		OnRefresh:   func(_ context.Context) error { return fs.ErrNotExist },
		OnNeighbors: func() []Neighbor { return nil },
	}
	fallbackCalled := false
	fallbackDB := &TestARPDB{
		OnRefresh: func(_ context.Context) error {
			fallbackCalled = true

			return nil
		},
		OnNeighbors: func() []Neighbor { return nil },
	}

	m := &mergingARPDB{
		primary:  []Interface{missingHostDB, procDB, ipNeighDB},
		fallback: fallbackDB,
		neighs: neighs{
			mu: &sync.RWMutex{},
			ns: make([]Neighbor, 0),
		},
	}

	require.NoError(t, m.Refresh(testutil.ContextWithTimeout(t, testTimeout)))
	assert.False(t, fallbackCalled)
	assert.Equal(t, []Neighbor{
		{Name: "my-nas", IP: ip4, MAC: mac4},
		{IP: ip6, MAC: mac6},
	}, m.Neighbors())
}
