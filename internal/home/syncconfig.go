package home

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// syncConfig holds configuration for built-in primary-to-replica and
// bidirectional mesh synchronization.
type syncConfig struct {
	Enabled            bool              `yaml:"enabled" json:"enabled"`
	NodeID             string            `yaml:"node_id,omitempty" json:"node_id,omitempty"`
	NodeName           string            `yaml:"node_name,omitempty" json:"node_name,omitempty"`
	LocalURL           string            `yaml:"local_url,omitempty" json:"local_url,omitempty"`
	MeshToken          string            `yaml:"mesh_token,omitempty" json:"-"`
	Cron               string            `yaml:"cron" json:"cron"`
	RunOnStart         bool              `yaml:"run_on_start" json:"run_on_start"`
	SyncOnConfigChange bool              `yaml:"sync_on_config_change" json:"sync_on_config_change"`
	ContinueOnError    bool              `yaml:"continue_on_error" json:"continue_on_error"`
	Features           syncFeatures      `yaml:"features" json:"features"`
	Replicas           []syncReplicaConf `yaml:"replicas" json:"replicas"`
}

// syncFeatures toggles individual configuration domains during synchronization.
type syncFeatures struct {
	GeneralSettings  bool `yaml:"general_settings" json:"general_settings"`
	ProtectionStatus bool `yaml:"protection_status" json:"protection_status"`
	QueryLogConfig   bool `yaml:"querylog_config" json:"querylog_config"`
	StatsConfig      bool `yaml:"stats_config" json:"stats_config"`
	Clients          bool `yaml:"clients" json:"clients"`
	Services         bool `yaml:"services" json:"services"`
	Filters          bool `yaml:"filters" json:"filters"`
	Rewrites         bool `yaml:"rewrites" json:"rewrites"`
	DNSServerConfig  bool `yaml:"dns_server_config" json:"dns_server_config"`
	DNSAccessLists   bool `yaml:"dns_access_lists" json:"dns_access_lists"`
	DHCPServerConfig bool `yaml:"dhcp_server_config" json:"dhcp_server_config"`
	DHCPStaticLeases bool `yaml:"dhcp_static_leases" json:"dhcp_static_leases"`
	Theme            bool `yaml:"theme" json:"theme"`

	// Extended fork features beyond stock adguardhome-sync:
	Notifications bool `yaml:"notifications" json:"notifications"`
	ACME          bool `yaml:"acme" json:"acme"`
	TLS           bool `yaml:"tls" json:"tls"`
}

// syncReplicaConf defines a single secondary/mesh AdGuard Home target.
type syncReplicaConf struct {
	ID                 string        `yaml:"id" json:"id"`
	Name               string        `yaml:"name" json:"name"`
	URL                string        `yaml:"url" json:"url"`
	Username           string        `yaml:"username" json:"username"`
	Password           string        `yaml:"password,omitempty" json:"password,omitempty"`
	HasPassword        bool          `yaml:"-" json:"has_password,omitempty"`
	Bidirectional      bool          `yaml:"bidirectional" json:"bidirectional"`
	PeerNodeID         string        `yaml:"peer_node_id,omitempty" json:"peer_node_id,omitempty"`
	MeshToken          string        `yaml:"mesh_token,omitempty" json:"-"`
	HasMeshToken       bool          `yaml:"-" json:"has_mesh_token,omitempty"`
	InsecureSkipVerify bool          `yaml:"insecure_skip_verify" json:"insecure_skip_verify"`
	Enabled            bool          `yaml:"enabled" json:"enabled"`
	AutoSetup          bool          `yaml:"auto_setup" json:"auto_setup"`
	SyncMode           string        `yaml:"sync_mode" json:"sync_mode"` // "auto" | "fork" | "standard"
	Features           *syncFeatures `yaml:"features,omitempty" json:"features,omitempty"`
}

func defaultSyncFeatures() syncFeatures {
	return syncFeatures{
		GeneralSettings:  true,
		ProtectionStatus: true,
		QueryLogConfig:   true,
		StatsConfig:      true,
		Clients:          true,
		Services:         true,
		Filters:          true,
		Rewrites:         true,
		DNSServerConfig:  true,
		DNSAccessLists:   true,
		DHCPServerConfig: false,
		DHCPStaticLeases: true,
		Theme:            true,
		Notifications:    true,
		ACME:             false,
		TLS:              false,
	}
}

func defaultSyncConfig() syncConfig {
	return syncConfig{
		Enabled:            false,
		Cron:               "*/10 * * * *",
		RunOnStart:         true,
		SyncOnConfigChange: true,
		ContinueOnError:    true,
		Features:           defaultSyncFeatures(),
		Replicas:           []syncReplicaConf{},
	}
}

func (c *syncConfig) ensureIdentity() {
	if c.NodeID == "" {
		b := make([]byte, 8)
		_, _ = rand.Read(b)
		c.NodeID = "node-" + hex.EncodeToString(b)
	}
	if c.MeshToken == "" {
		b := make([]byte, 32)
		_, _ = rand.Read(b)
		c.MeshToken = hex.EncodeToString(b)
	}
}

func (c *syncConfig) applyDefaults() {
	c.LocalURL = strings.TrimRight(strings.TrimSpace(c.LocalURL), "/")
	if c.Replicas == nil {
		c.Replicas = []syncReplicaConf{}
	}
	for i := range c.Replicas {
		if c.Replicas[i].ID == "" {
			c.Replicas[i].ID = fmt.Sprintf("replica-%d", i+1)
		}
		switch c.Replicas[i].SyncMode {
		case "auto", "fork", "standard":
		default:
			c.Replicas[i].SyncMode = "auto"
		}
		c.Replicas[i].URL = strings.TrimRight(strings.TrimSpace(c.Replicas[i].URL), "/")
	}
}

func (c *syncConfig) clone() syncConfig {
	out := *c
	out.Replicas = make([]syncReplicaConf, len(c.Replicas))
	for i, r := range c.Replicas {
		out.Replicas[i] = r
		if r.Features != nil {
			fCopy := *r.Features
			out.Replicas[i].Features = &fCopy
		}
	}

	return out
}

func (c *syncConfig) redactedCopy() syncConfig {
	out := c.clone()
	out.MeshToken = ""
	for i := range out.Replicas {
		out.Replicas[i].HasPassword = out.Replicas[i].Password != ""
		out.Replicas[i].Password = ""
		out.Replicas[i].HasMeshToken = out.Replicas[i].MeshToken != ""
		out.Replicas[i].MeshToken = ""
	}

	return out
}

func (c *syncConfig) validate() error {
	if strings.TrimSpace(c.Cron) != "" {
		if _, err := parseCronSchedule(c.Cron); err != nil {
			return fmt.Errorf("invalid cron expression: %w", err)
		}
	}

	seenIDs := make(map[string]struct{}, len(c.Replicas))
	for i, r := range c.Replicas {
		rawURL := strings.TrimSpace(r.URL)
		u, err := url.Parse(rawURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("replica %d: invalid url %q (expected http:// or https://)", i+1, r.URL)
		}
		switch r.SyncMode {
		case "", "auto", "fork", "standard":
		default:
			return fmt.Errorf("replica %d: invalid sync_mode %q", i+1, r.SyncMode)
		}
		if r.ID != "" {
			if _, dup := seenIDs[r.ID]; dup {
				return fmt.Errorf("duplicate replica id %q", r.ID)
			}
			seenIDs[r.ID] = struct{}{}
		}
	}

	return nil
}

// cronSchedule represents a parsed 5-field standard cron expression:
// minute hour day-of-month month day-of-week.
type cronSchedule struct {
	minutes [60]bool
	hours   [24]bool
	dom     [32]bool
	months  [13]bool
	dow     [7]bool
}

func parseCronSchedule(expr string) (*cronSchedule, error) {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return nil, fmt.Errorf("expected 5 cron fields, got %d", len(fields))
	}

	var s cronSchedule
	if err := fillCronField(fields[0], 0, 59, s.minutes[:]); err != nil {
		return nil, fmt.Errorf("minute field: %w", err)
	}
	if err := fillCronField(fields[1], 0, 23, s.hours[:]); err != nil {
		return nil, fmt.Errorf("hour field: %w", err)
	}
	if err := fillCronField(fields[2], 1, 31, s.dom[:]); err != nil {
		return nil, fmt.Errorf("day-of-month field: %w", err)
	}
	if err := fillCronField(fields[3], 1, 12, s.months[:]); err != nil {
		return nil, fmt.Errorf("month field: %w", err)
	}
	if err := fillCronField(fields[4], 0, 7, s.dow[:]); err != nil {
		return nil, fmt.Errorf("day-of-week field: %w", err)
	}

	return &s, nil
}

func fillCronField(field string, minVal, maxVal int, target []bool) error {
	for part := range strings.SplitSeq(field, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return fmt.Errorf("empty cron token")
		}

		step := 1
		rangeExpr := part
		if before, after, ok := strings.Cut(part, "/"); ok {
			rangeExpr = before
			n, err := strconv.Atoi(after)
			if err != nil || n <= 0 {
				return fmt.Errorf("invalid step %q", after)
			}
			step = n
		}

		start, end := minVal, maxVal
		switch {
		case rangeExpr == "*":
			// Full range [minVal, maxVal].
		case strings.Contains(rangeExpr, "-"):
			b, a, _ := strings.Cut(rangeExpr, "-")
			var err error
			start, err = strconv.Atoi(b)
			if err != nil {
				return fmt.Errorf("invalid range start %q", b)
			}
			end, err = strconv.Atoi(a)
			if err != nil {
				return fmt.Errorf("invalid range end %q", a)
			}
		default:
			v, err := strconv.Atoi(rangeExpr)
			if err != nil {
				return fmt.Errorf("invalid value %q", rangeExpr)
			}
			start = v
			if step == 1 {
				end = v
			}
		}

		if start < minVal || end > maxVal || start > end {
			return fmt.Errorf("value out of bounds [%d..%d]: %q", minVal, maxVal, part)
		}

		for v := start; v <= end; v += step {
			idx := v
			// Normalize cron Sunday=7 to Go Sunday=0 when filling dow.
			if maxVal == 7 && idx == 7 {
				idx = 0
			}
			target[idx] = true
		}
	}

	return nil
}

func (s *cronSchedule) nextAfter(after time.Time) (time.Time, bool) {
	t := after.Truncate(time.Minute).Add(time.Minute)
	// Search up to 366 days ahead.
	limit := t.Add(366 * 24 * time.Hour)
	for !t.After(limit) {
		if s.months[t.Month()] &&
			s.dom[t.Day()] &&
			s.dow[t.Weekday()] &&
			s.hours[t.Hour()] &&
			s.minutes[t.Minute()] {
			return t, true
		}
		t = t.Add(time.Minute)
	}

	return time.Time{}, false
}

// buildReplicaExport merges only enabled feature sections from origin onto
// baseline replica export snapshot, preserving disabled sections and never
// overwriting the replica's own sync configuration.
func buildReplicaExport(origin, baseline *exportConfig, f syncFeatures) *exportConfig {
	out := &exportConfig{
		Version: exportFormatVersion,
	}
	if baseline != nil {
		bCopy := *baseline
		out = &bCopy
		out.Version = exportFormatVersion
	}

	// Never push local cluster replica topology onto a secondary node.
	out.Sync = nil

	if f.GeneralSettings || f.Theme {
		if origin.General != nil {
			gen := exportGeneralConfig{}
			if out.General != nil {
				gen = *out.General
			}
			if f.Theme {
				if origin.General.Language != "" {
					gen.Language = origin.General.Language
				}
				if origin.General.Theme != "" {
					gen.Theme = origin.General.Theme
				}
			}
			out.General = &gen
		}
	}

	if f.ProtectionStatus {
		out.SafeBrowsing = origin.SafeBrowsing
		out.Parental = origin.Parental
		if origin.SafeSearch != nil {
			ss := *origin.SafeSearch
			out.SafeSearch = &ss
		}
	}

	if origin.DNS != nil && (f.DNSServerConfig || f.DNSAccessLists) {
		dnsOut := exportDNSConfig{}
		if out.DNS != nil {
			dnsOut = *out.DNS
		}
		if f.DNSServerConfig {
			// Copy full DNS server configuration while preserving access lists and
			// replica-local bind hosts/port.
			savedAllowed := dnsOut.AllowedClients
			savedDisallowed := dnsOut.DisallowedClients
			savedBlockedHosts := dnsOut.BlockedHosts
			savedBind := dnsOut.BindHosts
			savedPort := dnsOut.Port

			dnsOut = *origin.DNS
			if len(savedBind) > 0 {
				dnsOut.BindHosts = savedBind
			}
			if savedPort != 0 {
				dnsOut.Port = savedPort
			}
			if !f.DNSAccessLists {
				dnsOut.AllowedClients = savedAllowed
				dnsOut.DisallowedClients = savedDisallowed
				dnsOut.BlockedHosts = savedBlockedHosts
			}
		} else if f.DNSAccessLists {
			dnsOut.AllowedClients = origin.DNS.AllowedClients
			dnsOut.DisallowedClients = origin.DNS.DisallowedClients
			dnsOut.BlockedHosts = origin.DNS.BlockedHosts
		}
		out.DNS = &dnsOut
	}

	if origin.Filtering != nil && (f.Filters || f.Rewrites || f.Services || f.ProtectionStatus || f.DNSServerConfig) {
		fltOut := exportFilteringConfig{}
		if out.Filtering != nil {
			fltOut = *out.Filtering
		}
		if f.ProtectionStatus {
			fltOut.Enabled = origin.Filtering.Enabled
		}
		if f.Filters {
			fltOut.FilteringEnabled = origin.Filtering.FilteringEnabled
			fltOut.Interval = origin.Filtering.Interval
			fltOut.Filters = origin.Filtering.Filters
			fltOut.WhitelistFilters = origin.Filtering.WhitelistFilters
			fltOut.UserRules = origin.Filtering.UserRules
		}
		if f.Rewrites {
			fltOut.Rewrites = origin.Filtering.Rewrites
			fltOut.RewritesEnabled = origin.Filtering.RewritesEnabled
		}
		if f.Services && origin.Filtering.BlockedServices != nil {
			bs := *origin.Filtering.BlockedServices
			fltOut.BlockedServices = &bs
		}
		if f.DNSServerConfig {
			fltOut.BlockingMode = origin.Filtering.BlockingMode
			fltOut.BlockingIPv4 = origin.Filtering.BlockingIPv4
			fltOut.BlockingIPv6 = origin.Filtering.BlockingIPv6
			fltOut.ParentalBlockHost = origin.Filtering.ParentalBlockHost
			fltOut.SafeBrowsingBlockHost = origin.Filtering.SafeBrowsingBlockHost
			fltOut.BlockedResponseTTL = origin.Filtering.BlockedResponseTTL
			fltOut.SafeBrowsingCacheSize = origin.Filtering.SafeBrowsingCacheSize
			fltOut.SafeSearchCacheSize = origin.Filtering.SafeSearchCacheSize
			fltOut.ParentalCacheSize = origin.Filtering.ParentalCacheSize
			fltOut.CacheTime = origin.Filtering.CacheTime
		}
		out.Filtering = &fltOut
	}

	if f.QueryLogConfig && origin.QueryLog != nil {
		ql := *origin.QueryLog
		out.QueryLog = &ql
	}

	if f.StatsConfig && origin.Statistics != nil {
		st := *origin.Statistics
		out.Statistics = &st
	}

	if f.Clients && origin.Clients != nil {
		cl := *origin.Clients
		out.Clients = &cl
	}

	if f.DHCPServerConfig && origin.DHCP != nil {
		d := *origin.DHCP
		out.DHCP = &d
	}

	if f.TLS && origin.TLS != nil {
		t := *origin.TLS
		out.TLS = &t
	}

	if f.Notifications && origin.Notifications != nil {
		n := *origin.Notifications
		out.Notifications = &n
	}

	if f.ACME && origin.ACME != nil {
		a := *origin.ACME
		out.ACME = &a
	}

	return out
}
