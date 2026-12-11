//go:build linux

package arpdb

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"

	"github.com/AdguardTeam/AdGuardHome/internal/aghos"
	"github.com/AdguardTeam/golibs/logutil/slogutil"
	"github.com/AdguardTeam/golibs/osutil/executil"
	"github.com/AdguardTeam/golibs/stringutil"
)

func newARPDB(logger *slog.Logger, cmdCons executil.CommandConstructor) (arp Interface) {
	var parseF parseNeighsFunc
	if aghos.IsOpenWrt() {
		parseF = parseArpAWrt
	} else {
		parseF = parseArpA
	}

	return &mergingARPDB{
		primary: []Interface{
			// Optional Docker host proc mount (if mounted at /host/proc).
			&fsysARPDB{
				ns: &neighs{
					mu: &sync.RWMutex{},
					ns: make([]Neighbor, 0),
				},
				fsys:     rootDirFS,
				filename: "host/proc/net/arp",
			},
			// Standard Linux IPv4 kernel ARP table.
			&fsysARPDB{
				ns: &neighs{
					mu: &sync.RWMutex{},
					ns: make([]Neighbor, 0),
				},
				fsys:     rootDirFS,
				filename: "proc/net/arp",
			},
			// iproute2 neighbor table (includes IPv6 NDP neighbors).
			&cmdARPDB{
				logger:  logger,
				cmdCons: cmdCons,
				parse:   parseIPNeigh,
				ns: &neighs{
					mu: &sync.RWMutex{},
					ns: make([]Neighbor, 0),
				},
				cmd:  "ip",
				args: []string{"neigh"},
			},
		},
		fallback: &cmdARPDB{
			logger:  logger,
			cmdCons: cmdCons,
			parse:   parseF,
			ns: &neighs{
				mu: &sync.RWMutex{},
				ns: make([]Neighbor, 0),
			},
			cmd: "arp",
			// Use -n flag to avoid resolving the hostnames of the neighbors.
			// By default ARP attempts to resolve the hostnames via DNS.  See
			// man 8 arp.
			//
			// See also https://github.com/AdguardTeam/AdGuardHome/issues/3157.
			args: []string{"-a", "-n"},
		},
		neighs: neighs{
			mu: &sync.RWMutex{},
			ns: make([]Neighbor, 0),
		},
	}
}

// mergingARPDB merges neighbor entries from multiple Linux ARP/NDP sources
// (e.g. /host/proc/net/arp, /proc/net/arp, and `ip neigh`), falling back to
// `arp -a -n` only if none of the primary sources succeed.
type mergingARPDB struct {
	primary  []Interface
	fallback Interface
	neighs
}

// type check
var _ Interface = (*mergingARPDB)(nil)

// Refresh implements the [Interface] interface for *mergingARPDB.
func (m *mergingARPDB) Refresh(ctx context.Context) (err error) {
	var (
		errs         []error
		succeeded    int
		merged       = make([]Neighbor, 0)
		idxByIP      = make(map[netip.Addr]int)
		mergeEntries = func(src Interface) {
			for _, raw := range src.Neighbors() {
				ip := raw.IP.Unmap()
				if !ip.IsValid() || ip.IsUnspecified() || len(raw.MAC) == 0 || isZeroMAC(raw.MAC) {
					continue
				}
				if existingIdx, ok := idxByIP[ip]; ok {
					cur := &merged[existingIdx]
					if cur.Name == "" && raw.Name != "" {
						cur.Name = raw.Name
					}
					if len(cur.MAC) == 0 && len(raw.MAC) > 0 {
						cur.MAC = slices.Clone(raw.MAC)
					}

					continue
				}

				idxByIP[ip] = len(merged)
				merged = append(merged, Neighbor{
					Name: raw.Name,
					IP:   ip,
					MAC:  slices.Clone(raw.MAC),
				})
			}
		}
	)

	for _, src := range m.primary {
		if rErr := src.Refresh(ctx); rErr != nil {
			if !errors.Is(rErr, fs.ErrNotExist) {
				errs = append(errs, rErr)
			}

			continue
		}

		succeeded++
		mergeEntries(src)
	}

	if succeeded == 0 && m.fallback != nil {
		if rErr := m.fallback.Refresh(ctx); rErr != nil {
			errs = append(errs, rErr)
		} else {
			succeeded++
			mergeEntries(m.fallback)
		}
	}

	if succeeded == 0 {
		if len(errs) == 0 {
			return nil
		}

		return fmt.Errorf("each arpdb failed: %w", errors.Join(errs...))
	}

	m.reset(merged)

	return nil
}

// Neighbors implements the [Interface] interface for *mergingARPDB.
func (m *mergingARPDB) Neighbors() (ns []Neighbor) {
	return m.clone()
}

// fsysARPDB accesses the ARP cache file to update the database.
type fsysARPDB struct {
	ns       *neighs
	fsys     fs.FS
	filename string
}

// type check
var _ Interface = (*fsysARPDB)(nil)

// Refresh implements the [Interface] interface for *fsysARPDB.
func (arp *fsysARPDB) Refresh(_ context.Context) (err error) {
	var f fs.File
	f, err = arp.fsys.Open(arp.filename)
	if err != nil {
		return fmt.Errorf("opening %q: %w", arp.filename, err)
	}
	defer func() { _ = f.Close() }()

	sc := bufio.NewScanner(f)
	// Skip the header.
	if !sc.Scan() {
		return nil
	} else if err = sc.Err(); err != nil {
		return err
	}

	ns := make([]Neighbor, 0, arp.ns.len())
	for sc.Scan() {
		n := parseNeighbor(sc.Text())
		if n != nil {
			ns = append(ns, *n)
		}
	}

	arp.ns.reset(ns)

	return nil
}

// parseNeighbor parses line into *Neighbor.
func parseNeighbor(line string) (n *Neighbor) {
	fields := stringutil.SplitTrimmed(line, " ")
	if len(fields) != 6 {
		return nil
	}

	ip, err := netip.ParseAddr(fields[0])
	if err != nil || ip.IsUnspecified() {
		return nil
	}

	mac, err := net.ParseMAC(fields[3])
	if err != nil || isZeroMAC(mac) {
		return nil
	}

	return &Neighbor{
		IP:  ip,
		MAC: mac,
	}
}

func isZeroMAC(mac net.HardwareAddr) bool {
	for _, b := range mac {
		if b != 0 {
			return false
		}
	}

	return len(mac) > 0
}

// Neighbors implements the [Interface] interface for *fsysARPDB.
func (arp *fsysARPDB) Neighbors() (ns []Neighbor) {
	return arp.ns.clone()
}

// parseArpAWrt parses the output of the "arp -a -n" command on OpenWrt.  The
// expected input format:
//
//	IP address     HW type  Flags  HW address         Mask  Device
//	192.168.11.98  0x1      0x2    5a:92:df:a9:7e:28  *     wan
func parseArpAWrt(logger *slog.Logger, sc *bufio.Scanner, lenHint int) (ns []Neighbor) {
	// Skip the header.
	if !sc.Scan() {
		return nil
	}

	ns = make([]Neighbor, 0, lenHint)
	for sc.Scan() {
		ln := sc.Text()

		fields := strings.Fields(ln)
		if len(fields) < 4 {
			continue
		}

		n, err := newNeighbor("", fields[0], fields[3])
		if err != nil {
			logger.Debug("parsing arp output", "line", ln, slogutil.KeyError, err)

			continue
		}

		if isZeroMAC(n.MAC) {
			continue
		}

		ns = append(ns, *n)
	}

	return ns
}

// parseArpA parses the output of the "arp -a -n" command on Linux.  The
// expected input format:
//
//	hostname (192.168.1.1) at ab:cd:ef:ab:cd:ef [ether] on enp0s3
func parseArpA(logger *slog.Logger, sc *bufio.Scanner, lenHint int) (ns []Neighbor) {
	ns = make([]Neighbor, 0, lenHint)
	for sc.Scan() {
		ln := sc.Text()

		fields := strings.Fields(ln)
		if len(fields) < 4 {
			continue
		}

		ipStr := fields[1]
		if len(ipStr) < 2 {
			continue
		}

		host := validatedHostname(logger, fields[0])
		n, err := newNeighbor(host, ipStr[1:len(ipStr)-1], fields[3])
		if err != nil {
			logger.Debug("parsing arp output", "line", ln, slogutil.KeyError, err)

			continue
		}

		if isZeroMAC(n.MAC) {
			continue
		}

		ns = append(ns, *n)
	}

	return ns
}

// parseIPNeigh parses the output of the "ip neigh" command on Linux.  The
// expected input format:
//
//	192.168.1.1 dev enp0s3 lladdr ab:cd:ef:ab:cd:ef REACHABLE
func parseIPNeigh(logger *slog.Logger, sc *bufio.Scanner, lenHint int) (ns []Neighbor) {
	ns = make([]Neighbor, 0, lenHint)
	for sc.Scan() {
		ln := sc.Text()

		fields := strings.Fields(ln)
		if len(fields) < 4 {
			continue
		}

		llIdx := slices.Index(fields, "lladdr")
		if llIdx == -1 || llIdx+1 >= len(fields) {
			continue
		}

		n, err := newNeighbor("", fields[0], fields[llIdx+1])
		if err != nil {
			logger.Debug("parsing arp output", "line", ln, slogutil.KeyError, err)

			continue
		}

		if isZeroMAC(n.MAC) {
			continue
		}

		ns = append(ns, *n)
	}

	return ns
}
