package home

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"time"

	"github.com/AdguardTeam/AdGuardHome/internal/client"
	"github.com/AdguardTeam/golibs/errors"
)

const (
	syncHTTPTimeout     = 12 * time.Second
	syncMaxRespBytes    = 4 * 1024 * 1024
	syncModeFork        = "fork"
	syncModeStandard    = "standard"
	syncModeAuto        = "auto"
	syncModeMesh        = "mesh"
	syncMeshTokenHeader = "X-AGH-Sync-Token"
	syncPeerIDHeader    = "X-AGH-Sync-Peer-ID"
	syncPeerNameHeader  = "X-AGH-Sync-Peer-Name"
	syncPeerURLHeader   = "X-AGH-Sync-Peer-URL"
)

type replicaClient struct {
	baseURL    string
	username   string
	password   string
	meshToken  string
	peerID     string
	peerName   string
	peerURL    string
	http       *http.Client
	useCook    bool
}

func newReplicaClient(rep syncReplicaConf, local ...syncConfig) (*replicaClient, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}

	tr := &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: rep.InsecureSkipVerify,
		},
		TLSHandshakeTimeout: 5 * time.Second,
		IdleConnTimeout:     30 * time.Second,
	}

	rc := &replicaClient{
		baseURL:   strings.TrimRight(strings.TrimSpace(rep.URL), "/"),
		username:  rep.Username,
		password:  rep.Password,
		meshToken: rep.MeshToken,
		http: &http.Client{
			Timeout:   syncHTTPTimeout,
			Transport: tr,
			Jar:       jar,
		},
	}
	if len(local) > 0 {
		rc.peerID = local[0].NodeID
		rc.peerName = local[0].NodeName
		rc.peerURL = local[0].LocalURL
	}

	return rc, nil
}

func (c *replicaClient) doJSON(
	ctx context.Context,
	method, path string,
	reqBody any,
	respTarget any,
) (int, []byte, error) {
	var bodyBytes []byte
	if reqBody != nil {
		var err error
		bodyBytes, err = json.Marshal(reqBody)
		if err != nil {
			return 0, nil, fmt.Errorf("marshal %s %s: %w", method, path, err)
		}
	}

	status, raw, err := c.sendOnce(ctx, method, path, bodyBytes)
	if err == nil && status == http.StatusUnauthorized && !c.useCook && c.username != "" {
		// Retry once using cookie-based /control/login in case BasicAuth is
		// disabled by reverse proxy or middleware.
		if loginErr := c.login(ctx); loginErr == nil {
			c.useCook = true
			status, raw, err = c.sendOnce(ctx, method, path, bodyBytes)
		}
	}
	if err != nil {
		return status, raw, err
	}

	if respTarget != nil && status >= 200 && status < 300 && len(raw) > 0 {
		if err := json.Unmarshal(raw, respTarget); err != nil {
			return status, raw, fmt.Errorf("decode %s %s response: %w", method, path, err)
		}
	}

	return status, raw, nil
}

func (c *replicaClient) sendOnce(
	ctx context.Context,
	method, path string,
	bodyBytes []byte,
) (int, []byte, error) {
	var r io.Reader
	if bodyBytes != nil {
		r = bytes.NewReader(bodyBytes)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, r)
	if err != nil {
		return 0, nil, err
	}
	if bodyBytes != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	if c.meshToken != "" {
		req.Header.Set(syncMeshTokenHeader, c.meshToken)
	}
	if c.peerID != "" {
		req.Header.Set(syncPeerIDHeader, c.peerID)
	}
	if c.peerName != "" {
		req.Header.Set(syncPeerNameHeader, c.peerName)
	}
	if c.peerURL != "" {
		req.Header.Set(syncPeerURLHeader, c.peerURL)
	}
	if !c.useCook && (c.username != "" || c.password != "") {
		req.SetBasicAuth(c.username, c.password)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { err = errors.WithDeferred(err, resp.Body.Close()) }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, syncMaxRespBytes))
	if err != nil {
		return resp.StatusCode, nil, err
	}

	return resp.StatusCode, raw, nil
}

func (c *replicaClient) login(ctx context.Context) error {
	payload := map[string]string{
		"name":     c.username,
		"password": c.password,
	}
	status, raw, err := c.sendOnce(ctx, http.MethodPost, "/control/login", mustJSON(payload))
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("login failed (%d): %s", status, strings.TrimSpace(string(raw)))
	}

	return nil
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

type replicaStatusResp struct {
	Version           string `json:"version"`
	Language          string `json:"language"`
	Theme             string `json:"theme"`
	ProtectionEnabled bool   `json:"protection_enabled"`
	Running           bool   `json:"running"`
}

type replicaProbeResult struct {
	Reachable         bool   `json:"reachable"`
	NeedsInstall      bool   `json:"needs_install,omitempty"`
	SupportsForkSync  bool   `json:"supports_fork_sync"`
	Version           string `json:"version,omitempty"`
	Language          string `json:"language,omitempty"`
	Theme             string `json:"theme,omitempty"`
	ProtectionEnabled bool   `json:"protection_enabled,omitempty"`
	Error             string `json:"error,omitempty"`
}

func probeReplica(ctx context.Context, rep syncReplicaConf, local ...syncConfig) replicaProbeResult {
	client, err := newReplicaClient(rep, local...)
	if err != nil {
		return replicaProbeResult{Error: err.Error()}
	}

	var st replicaStatusResp
	status, raw, err := client.doJSON(ctx, http.MethodGet, "/control/status", nil, &st)
	if err != nil {
		return replicaProbeResult{Error: err.Error()}
	}

	if status == http.StatusNotFound || status == http.StatusFound || status == http.StatusTemporaryRedirect {
		// Check whether instance is unconfigured (install wizard).
		installStatus, _, _ := client.doJSON(ctx, http.MethodGet, "/control/install/get_addresses", nil, nil)
		if installStatus == http.StatusOK {
			return replicaProbeResult{
				Reachable:    true,
				NeedsInstall: true,
			}
		}

		return replicaProbeResult{Error: fmt.Sprintf("HTTP %d from /control/status", status)}
	}
	if status < 200 || status >= 300 {
		return replicaProbeResult{Error: fmt.Sprintf("HTTP %d: %s", status, strings.TrimSpace(string(raw)))}
	}

	var expStatus int
	var expErr error
	if rep.MeshToken != "" {
		expStatus, _, expErr = client.doJSON(ctx, http.MethodGet, "/control/sync/mesh/export", nil, nil)
	} else {
		expStatus, _, expErr = client.doJSON(ctx, http.MethodGet, "/control/settings/export", nil, nil)
	}
	supportsFork := expErr == nil && expStatus == http.StatusOK

	return replicaProbeResult{
		Reachable:         true,
		SupportsForkSync:  supportsFork,
		Version:           st.Version,
		Language:          st.Language,
		Theme:             st.Theme,
		ProtectionEnabled: st.ProtectionEnabled,
	}
}

func runAutoSetupIfNeeded(ctx context.Context, client *replicaClient, rep syncReplicaConf) error {
	payload := map[string]any{
		"web": map[string]any{
			"ip":      "0.0.0.0",
			"port":    3000,
			"autofix": false,
		},
		"dns": map[string]any{
			"ip":      "0.0.0.0",
			"port":    53,
			"autofix": false,
		},
		"username": rep.Username,
		"password": rep.Password,
	}
	status, raw, err := client.doJSON(ctx, http.MethodPost, "/control/install/configure", payload, nil)
	if err != nil {
		return fmt.Errorf("autoSetup configure: %w", err)
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("autoSetup HTTP %d: %s", status, strings.TrimSpace(string(raw)))
	}

	return nil
}

type syncMeshPairReq struct {
	PeerID             string       `json:"peer_id"`
	PeerName           string       `json:"peer_name"`
	PeerURL            string       `json:"peer_url"`
	PeerToken          string       `json:"peer_token"`
	Cron               string       `json:"cron,omitempty"`
	SyncOnConfigChange bool         `json:"sync_on_config_change"`
	Bidirectional      bool         `json:"bidirectional"`
	Features           syncFeatures `json:"features"`
}

type syncMeshPairResp struct {
	NodeID       string `json:"node_id"`
	NodeName     string `json:"node_name"`
	MeshToken    string `json:"mesh_token"`
	SupportsMesh bool   `json:"supports_mesh"`
}

type syncMeshPushReq struct {
	SenderID   string        `json:"sender_id"`
	SenderName string        `json:"sender_name,omitempty"`
	Visited    []string      `json:"visited,omitempty"`
	Features   syncFeatures  `json:"features"`
	Snapshot   *exportConfig `json:"snapshot"`
}

type syncMeshPushResp struct {
	Status   string   `json:"status"` // "ok" | "unchanged" | "loop_skipped"
	Warnings []string `json:"warnings,omitempty"`
}

type syncMeshUnpairReq struct {
	PeerID  string `json:"peer_id,omitempty"`
	PeerURL string `json:"peer_url,omitempty"`
}

// unpairMeshPeer notifies rep via POST /control/sync/mesh/unpair so the peer
// removes its reverse mesh link and stops pushing back to this node.
func unpairMeshPeer(
	ctx context.Context,
	localCfg syncConfig,
	rep syncReplicaConf,
) error {
	if rep.URL == "" {
		return nil
	}

	rc, err := newReplicaClient(rep, localCfg)
	if err != nil {
		return err
	}

	reqBody := syncMeshUnpairReq{
		PeerID:  localCfg.NodeID,
		PeerURL: localCfg.LocalURL,
	}

	status, raw, err := rc.doJSON(ctx, http.MethodPost, "/control/sync/mesh/unpair", reqBody, nil)
	if err != nil {
		return err
	}
	if status == http.StatusNotFound || status == http.StatusMethodNotAllowed {
		return nil
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("mesh unpair HTTP %d: %s", status, strings.TrimSpace(string(raw)))
	}

	return nil
}

// pairWithMeshPeer calls POST /control/sync/mesh/pair on rep using its admin
// credentials so rep automatically adds this node back as an enabled mesh peer.
func pairWithMeshPeer(
	ctx context.Context,
	localCfg syncConfig,
	rep syncReplicaConf,
) (peerNodeID, peerToken string, err error) {
	if localCfg.LocalURL == "" || localCfg.NodeID == "" || localCfg.MeshToken == "" {
		return "", "", nil
	}

	rc, err := newReplicaClient(rep, localCfg)
	if err != nil {
		return "", "", err
	}

	reqBody := syncMeshPairReq{
		PeerID:             localCfg.NodeID,
		PeerName:           localCfg.NodeName,
		PeerURL:            localCfg.LocalURL,
		PeerToken:          localCfg.MeshToken,
		Cron:               localCfg.Cron,
		SyncOnConfigChange: localCfg.SyncOnConfigChange,
		Bidirectional:      true,
		Features:           localCfg.Features,
	}
	if rep.Features != nil {
		reqBody.Features = *rep.Features
	}

	var resp syncMeshPairResp
	status, raw, err := rc.doJSON(ctx, http.MethodPost, "/control/sync/mesh/pair", reqBody, &resp)
	if err != nil {
		return "", "", err
	}
	if status == http.StatusNotFound || status == http.StatusMethodNotAllowed {
		// Remote is stock AdGuard Home (doesn't support mesh auto-pairing).
		return "", "", nil
	}
	if status < 200 || status >= 300 {
		return "", "", fmt.Errorf("mesh pair HTTP %d: %s", status, strings.TrimSpace(string(raw)))
	}

	return resp.NodeID, resp.MeshToken, nil
}

type replicaSyncSummary struct {
	ModeUsed       string
	Version        string
	SectionsSynced []string
	SectionsFailed []string
	Unchanged      bool
	Err            error
}

func syncReplica(
	ctx context.Context,
	origin *exportConfig,
	rep syncReplicaConf,
	localCfg syncConfig,
	visited []string,
) replicaSyncSummary {
	summary := replicaSyncSummary{}

	rc, err := newReplicaClient(rep, localCfg)
	if err != nil {
		summary.Err = err
		return summary
	}

	features := localCfg.Features
	if rep.Features != nil {
		features = *rep.Features
	}

	// Paired mesh push path (works even without storing peer's admin password).
	if rep.MeshToken != "" && rep.SyncMode != syncModeStandard {
		var baseline exportConfig
		mStatus, mRaw, mErr := rc.doJSON(ctx, http.MethodGet, "/control/sync/mesh/export", nil, &baseline)
		if mErr == nil && mStatus == http.StatusOK {
			summary.ModeUsed = syncModeMesh
			desired := buildReplicaExport(origin, &baseline, features)
			normBaseline := baseline
			normBaseline.Version = exportFormatVersion
			normBaseline.Sync = nil
			if bytes.Equal(mustJSON(desired), mustJSON(&normBaseline)) {
				summary.Unchanged = true
				return summary
			}

			pushReq := syncMeshPushReq{
				SenderID:   localCfg.NodeID,
				SenderName: localCfg.NodeName,
				Visited:    visited,
				Features:   features,
				Snapshot:   desired,
			}
			var pushResp syncMeshPushResp
			pStatus, pRaw, pErr := rc.doJSON(ctx, http.MethodPost, "/control/sync/mesh/push", pushReq, &pushResp)
			if pErr != nil {
				summary.SectionsFailed = append(summary.SectionsFailed, "snapshot")
				summary.Err = pErr
				return summary
			}
			if pStatus < 200 || pStatus >= 300 {
				summary.SectionsFailed = append(summary.SectionsFailed, "snapshot")
				summary.Err = fmt.Errorf("mesh/push HTTP %d: %s", pStatus, strings.TrimSpace(string(pRaw)))
				return summary
			}
			if pushResp.Status == "unchanged" || pushResp.Status == "loop_skipped" {
				summary.Unchanged = true
				return summary
			}

			summary.SectionsSynced = listEnabledFeatureNames(features)
			if features.DHCPStaticLeases {
				syncStaticLeasesStep(ctx, rc, localCfg.ContinueOnError, &summary)
			}
			return summary
		}
		if mErr != nil && rep.Username == "" {
			summary.Err = mErr
			return summary
		}
		if mStatus >= 400 && mStatus != http.StatusNotFound && rep.Username == "" {
			summary.Err = fmt.Errorf("mesh export HTTP %d: %s", mStatus, strings.TrimSpace(string(mRaw)))
			return summary
		}
	}

	var st replicaStatusResp
	status, raw, err := rc.doJSON(ctx, http.MethodGet, "/control/status", nil, &st)
	if err != nil {
		summary.Err = err
		return summary
	}

	if (status == http.StatusNotFound || status == http.StatusFound || status == http.StatusTemporaryRedirect) && rep.AutoSetup {
		if setupErr := runAutoSetupIfNeeded(ctx, rc, rep); setupErr != nil {
			summary.Err = setupErr
			return summary
		}
		status, raw, err = rc.doJSON(ctx, http.MethodGet, "/control/status", nil, &st)
		if err != nil {
			summary.Err = err
			return summary
		}
	}

	if status < 200 || status >= 300 {
		summary.Err = fmt.Errorf("status check failed (%d): %s", status, strings.TrimSpace(string(raw)))
		return summary
	}
	summary.Version = st.Version

	// Fork-native atomic snapshot sync (unless explicit standard mode requested).
	if rep.SyncMode != syncModeStandard {
		var baseline exportConfig
		expStatus, expRaw, expErr := rc.doJSON(ctx, http.MethodGet, "/control/settings/export", nil, &baseline)
		if expErr == nil && expStatus == http.StatusOK {
			summary.ModeUsed = syncModeFork
			err = syncViaForkSnapshot(ctx, rc, origin, &baseline, features, &summary)
			if err != nil && !localCfg.ContinueOnError {
				summary.Err = err
				return summary
			}
			if err != nil {
				summary.Err = err
			}

			if features.DHCPStaticLeases {
				syncStaticLeasesStep(ctx, rc, localCfg.ContinueOnError, &summary)
			}

			return summary
		}
		if rep.SyncMode == syncModeFork {
			if expErr != nil {
				summary.Err = fmt.Errorf("fork export endpoint error: %w", expErr)
			} else {
				summary.Err = fmt.Errorf("replica does not support /control/settings/export (HTTP %d): %s",
					expStatus, strings.TrimSpace(string(expRaw)))
			}

			return summary
		}
	}

	// Standard upstream-compatible REST API synchronization.
	summary.ModeUsed = syncModeStandard
	syncViaStandardREST(ctx, rc, origin, features, localCfg.ContinueOnError, &summary)
	return summary
}

func syncViaForkSnapshot(
	ctx context.Context,
	client *replicaClient,
	origin, baseline *exportConfig,
	features syncFeatures,
	summary *replicaSyncSummary,
) error {
	desired := buildReplicaExport(origin, baseline, features)

	// Compare desired against normalized baseline so unchanged replicas skip import.
	normBaseline := *baseline
	normBaseline.Version = exportFormatVersion
	normBaseline.Sync = nil
	if bytes.Equal(mustJSON(desired), mustJSON(&normBaseline)) {
		summary.Unchanged = true
		return nil
	}

	status, raw, err := client.doJSON(ctx, http.MethodPost, "/control/settings/import", desired, nil)
	if err != nil {
		summary.SectionsFailed = append(summary.SectionsFailed, "snapshot")
		return err
	}
	if status < 200 || status >= 300 {
		summary.SectionsFailed = append(summary.SectionsFailed, "snapshot")
		return fmt.Errorf("settings/import HTTP %d: %s", status, strings.TrimSpace(string(raw)))
	}

	summary.SectionsSynced = listEnabledFeatureNames(features)
	return nil
}

func listEnabledFeatureNames(f syncFeatures) []string {
	var out []string
	if f.ProtectionStatus {
		out = append(out, "protection_status")
	}
	if f.DNSServerConfig {
		out = append(out, "dns_server_config")
	}
	if f.DNSAccessLists {
		out = append(out, "dns_access_lists")
	}
	if f.Filters {
		out = append(out, "filters")
	}
	if f.Rewrites {
		out = append(out, "rewrites")
	}
	if f.Services {
		out = append(out, "services")
	}
	if f.Clients {
		out = append(out, "clients")
	}
	if f.DHCPServerConfig {
		out = append(out, "dhcp_server_config")
	}
	if f.QueryLogConfig {
		out = append(out, "querylog_config")
	}
	if f.StatsConfig {
		out = append(out, "stats_config")
	}
	if f.Theme {
		out = append(out, "theme")
	}
	if f.Notifications {
		out = append(out, "notifications")
	}
	if f.ACME {
		out = append(out, "acme")
	}
	if f.TLS {
		out = append(out, "tls")
	}

	return out
}

func syncViaStandardREST(
	ctx context.Context,
	client *replicaClient,
	origin *exportConfig,
	f syncFeatures,
	continueOnError bool,
	summary *replicaSyncSummary,
) {
	runStep := func(name string, fn func() error) bool {
		if err := fn(); err != nil {
			summary.SectionsFailed = append(summary.SectionsFailed, name)
			summary.Err = errors.Join(summary.Err, fmt.Errorf("%s: %w", name, err))
			return continueOnError
		}
		summary.SectionsSynced = append(summary.SectionsSynced, name)
		return true
	}

	if f.ProtectionStatus {
		if !runStep("protection_status", func() error {
			return syncProtectionStatusREST(ctx, client, origin)
		}) {
			return
		}
	}

	if f.DNSServerConfig && origin.DNS != nil {
		if !runStep("dns_server_config", func() error {
			return syncDNSConfigREST(ctx, client, origin)
		}) {
			return
		}
	}

	if f.DNSAccessLists && origin.DNS != nil {
		if !runStep("dns_access_lists", func() error {
			return expectOK(client.doJSON(ctx, http.MethodPost, "/control/access/set", map[string]any{
				"allowed_clients":    nonNilStrings(origin.DNS.AllowedClients),
				"disallowed_clients": nonNilStrings(origin.DNS.DisallowedClients),
				"blocked_hosts":      nonNilStrings(origin.DNS.BlockedHosts),
			}, nil))
		}) {
			return
		}
	}

	if f.Filters && origin.Filtering != nil {
		if !runStep("filters", func() error {
			return syncFiltersREST(ctx, client, origin)
		}) {
			return
		}
	}

	if f.Rewrites && origin.Filtering != nil {
		if !runStep("rewrites", func() error {
			return syncRewritesREST(ctx, client, origin)
		}) {
			return
		}
	}

	if f.Services && origin.Filtering != nil && origin.Filtering.BlockedServices != nil {
		if !runStep("services", func() error {
			return expectOK(client.doJSON(ctx, http.MethodPut, "/control/blocked_services/update", map[string]any{
				"ids":      nonNilStrings(origin.Filtering.BlockedServices.IDs),
				"schedule": origin.Filtering.BlockedServices.Schedule,
			}, nil))
		}) {
			return
		}
	}

	if f.Clients && origin.Clients != nil {
		if !runStep("clients", func() error {
			return syncClientsREST(ctx, client)
		}) {
			return
		}
	}

	if f.QueryLogConfig && origin.QueryLog != nil {
		if !runStep("querylog_config", func() error {
			return expectOK(client.doJSON(ctx, http.MethodPut, "/control/querylog/config/update", map[string]any{
				"enabled":             origin.QueryLog.Enabled,
				"interval":            origin.QueryLog.Interval * 3600000,
				"anonymize_client_ip": origin.QueryLog.AnonymizeClientIP,
				"ignored":             nonNilStrings(origin.QueryLog.Ignored),
			}, nil))
		}) {
			return
		}
	}

	if f.StatsConfig && origin.Statistics != nil {
		if !runStep("stats_config", func() error {
			return expectOK(client.doJSON(ctx, http.MethodPut, "/control/stats/config/update", map[string]any{
				"enabled":  origin.Statistics.Enabled,
				"interval": origin.Statistics.Interval * 3600000,
				"ignored":  nonNilStrings(origin.Statistics.Ignored),
			}, nil))
		}) {
			return
		}
	}

	if f.DHCPServerConfig && origin.DHCP != nil {
		if !runStep("dhcp_server_config", func() error {
			return expectOK(client.doJSON(ctx, http.MethodPost, "/control/dhcp/set_config", origin.DHCP, nil))
		}) {
			return
		}
	}

	if f.DHCPStaticLeases {
		if !syncStaticLeasesStep(ctx, client, continueOnError, summary) {
			return
		}
	}

	if f.Theme && origin.General != nil && (origin.General.Language != "" || origin.General.Theme != "") {
		if !runStep("theme", func() error {
			return syncThemeREST(ctx, client, origin.General)
		}) {
			return
		}
	}
}

func expectOK(status int, raw []byte, err error) error {
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("HTTP %d: %s", status, strings.TrimSpace(string(raw)))
	}

	return nil
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}

	return s
}

func syncProtectionStatusREST(ctx context.Context, client *replicaClient, origin *exportConfig) error {
	if origin.Filtering != nil {
		if err := expectOK(client.doJSON(ctx, http.MethodPost, "/control/dns_config", map[string]any{
			"protection_enabled": origin.Filtering.Enabled,
		}, nil)); err != nil {
			return err
		}
	}

	if origin.SafeBrowsing != nil {
		ep := "/control/safebrowsing/disable"
		if *origin.SafeBrowsing {
			ep = "/control/safebrowsing/enable"
		}
		if err := expectOK(client.doJSON(ctx, http.MethodPost, ep, nil, nil)); err != nil {
			return err
		}
	}

	if origin.Parental != nil {
		ep := "/control/parental/disable"
		if *origin.Parental {
			ep = "/control/parental/enable"
		}
		if err := expectOK(client.doJSON(ctx, http.MethodPost, ep, nil, nil)); err != nil {
			return err
		}
	}

	if origin.SafeSearch != nil {
		if err := expectOK(client.doJSON(ctx, http.MethodPut, "/control/safesearch/settings", origin.SafeSearch, nil)); err != nil {
			return err
		}
	}

	return nil
}

func syncDNSConfigREST(ctx context.Context, rc *replicaClient, origin *exportConfig) error {
	payload := map[string]any{
		"upstream_dns":              nonNilStrings(origin.DNS.UpstreamDNS),
		"bootstrap_dns":             nonNilStrings(origin.DNS.BootstrapDNS),
		"fallback_dns":              nonNilStrings(origin.DNS.FallbackDNS),
		"upstream_mode":             origin.DNS.UpstreamMode,
		"ratelimit":                 origin.DNS.Ratelimit,
		"dnssec_enabled":            origin.DNS.EnableDNSSEC,
		"disable_ipv6":              origin.DNS.AAAADisabled,
		"cache_enabled":             origin.DNS.CacheEnabled,
		"cache_size":                origin.DNS.CacheSize,
		"cache_ttl_min":             origin.DNS.CacheMinTTL,
		"cache_ttl_max":             origin.DNS.CacheMaxTTL,
		"cache_optimistic":          origin.DNS.CacheOptimistic,
		"use_private_ptr_resolvers": origin.DNS.UsePrivateRDNS,
		"local_ptr_upstreams":       nonNilStrings(origin.DNS.LocalPTRUpstream),
	}
	if origin.Filtering != nil && origin.Filtering.BlockingMode != "" {
		payload["blocking_mode"] = origin.Filtering.BlockingMode
		if origin.Filtering.BlockingIPv4 != nil && origin.Filtering.BlockingIPv4.IsValid() && !origin.Filtering.BlockingIPv4.IsUnspecified() {
			payload["blocking_ipv4"] = origin.Filtering.BlockingIPv4.String()
		}
		if origin.Filtering.BlockingIPv6 != nil && origin.Filtering.BlockingIPv6.IsValid() && !origin.Filtering.BlockingIPv6.IsUnspecified() {
			payload["blocking_ipv6"] = origin.Filtering.BlockingIPv6.String()
		}
	}

	return expectOK(rc.doJSON(ctx, http.MethodPost, "/control/dns_config", payload, nil))
}

type remoteFilterList struct {
	URL     string `json:"url"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

type remoteFilteringStatus struct {
	Filters          []remoteFilterList `json:"filters"`
	WhitelistFilters []remoteFilterList `json:"whitelist_filters"`
}

func syncFiltersREST(ctx context.Context, client *replicaClient, origin *exportConfig) error {
	if err := expectOK(client.doJSON(ctx, http.MethodPost, "/control/filtering/config", map[string]any{
		"enabled":  origin.Filtering.FilteringEnabled,
		"interval": origin.Filtering.Interval,
	}, nil)); err != nil {
		return err
	}

	var remote remoteFilteringStatus
	if err := expectOK(client.doJSON(ctx, http.MethodGet, "/control/filtering/status", nil, &remote)); err != nil {
		return err
	}

	if err := syncFilterSlice(ctx, client, remote.Filters, origin.Filtering.Filters, false); err != nil {
		return err
	}
	if err := syncFilterSlice(ctx, client, remote.WhitelistFilters, origin.Filtering.WhitelistFilters, true); err != nil {
		return err
	}

	return expectOK(client.doJSON(ctx, http.MethodPost, "/control/filtering/set_rules", map[string]any{
		"rules": nonNilStrings(origin.Filtering.UserRules),
	}, nil))
}

func syncFilterSlice(
	ctx context.Context,
	client *replicaClient,
	remote []remoteFilterList,
	local any,
	whitelist bool,
) error {
	// Convert local filtering.FilterYAML slice into generic list via JSON roundtrip
	// to avoid tight coupling to unexported fields.
	var want []remoteFilterList
	_ = json.Unmarshal(mustJSON(local), &want)

	remoteByURL := make(map[string]remoteFilterList, len(remote))
	for _, r := range remote {
		remoteByURL[r.URL] = r
	}

	wantURLs := make(map[string]struct{}, len(want))
	for _, w := range want {
		wantURLs[w.URL] = struct{}{}
		cur, exists := remoteByURL[w.URL]
		if !exists {
			if err := expectOK(client.doJSON(ctx, http.MethodPost, "/control/filtering/add_url", map[string]any{
				"name":      w.Name,
				"url":       w.URL,
				"whitelist": whitelist,
			}, nil)); err != nil {
				return err
			}
			if !w.Enabled {
				_ = expectOK(client.doJSON(ctx, http.MethodPost, "/control/filtering/set_url", map[string]any{
					"url":       w.URL,
					"whitelist": whitelist,
					"data":      map[string]any{"name": w.Name, "url": w.URL, "enabled": false},
				}, nil))
			}
		} else if cur.Name != w.Name || cur.Enabled != w.Enabled {
			if err := expectOK(client.doJSON(ctx, http.MethodPost, "/control/filtering/set_url", map[string]any{
				"url":       w.URL,
				"whitelist": whitelist,
				"data":      map[string]any{"name": w.Name, "url": w.URL, "enabled": w.Enabled},
			}, nil)); err != nil {
				return err
			}
		}
	}

	for _, r := range remote {
		if _, keep := wantURLs[r.URL]; !keep {
			if err := expectOK(client.doJSON(ctx, http.MethodPost, "/control/filtering/remove_url", map[string]any{
				"url":       r.URL,
				"whitelist": whitelist,
			}, nil)); err != nil {
				return err
			}
		}
	}

	return nil
}

type remoteRewriteEntry struct {
	Domain  string `json:"domain"`
	Answer  string `json:"answer"`
	Enabled bool   `json:"enabled"`
}

func syncRewritesREST(ctx context.Context, client *replicaClient, origin *exportConfig) error {
	var remote []remoteRewriteEntry
	if err := expectOK(client.doJSON(ctx, http.MethodGet, "/control/rewrite/list", nil, &remote)); err != nil {
		return err
	}

	key := func(d, a string) string { return d + "\x00" + a }
	wantMap := make(map[string]exportRewrite, len(origin.Filtering.Rewrites))
	for _, w := range origin.Filtering.Rewrites {
		wantMap[key(w.Domain, w.Answer)] = *w
	}

	remoteMap := make(map[string]remoteRewriteEntry, len(remote))
	for _, r := range remote {
		remoteMap[key(r.Domain, r.Answer)] = r
		if _, keep := wantMap[key(r.Domain, r.Answer)]; !keep {
			if err := expectOK(client.doJSON(ctx, http.MethodPost, "/control/rewrite/delete", r, nil)); err != nil {
				return err
			}
		}
	}

	for _, w := range origin.Filtering.Rewrites {
		cur, exists := remoteMap[key(w.Domain, w.Answer)]
		if !exists {
			if err := expectOK(client.doJSON(ctx, http.MethodPost, "/control/rewrite/add", w, nil)); err != nil {
				return err
			}
		} else if cur.Enabled != w.Enabled {
			if err := expectOK(client.doJSON(ctx, http.MethodPut, "/control/rewrite/update", map[string]any{
				"target": cur,
				"update": w,
			}, nil)); err != nil {
				return err
			}
		}
	}

	return nil
}

type remoteClientsResp struct {
	Clients []*clientJSON `json:"clients"`
}

func syncClientsREST(ctx context.Context, rc *replicaClient) error {
	var list remoteClientsResp
	if err := expectOK(rc.doJSON(ctx, http.MethodGet, "/control/clients", nil, &list)); err != nil {
		return err
	}

	remoteByName := make(map[string]*clientJSON, len(list.Clients))
	for _, c := range list.Clients {
		remoteByName[c.Name] = c
	}

	want := listLocalPersistentClientsJSON()
	wantNames := make(map[string]struct{}, len(want))
	for _, w := range want {
		wantNames[w.Name] = struct{}{}
	}

	for _, w := range want {
		cur, exists := remoteByName[w.Name]
		if !exists {
			if err := expectOK(rc.doJSON(ctx, http.MethodPost, "/control/clients/add", w, nil)); err != nil {
				return err
			}
		} else if !bytes.Equal(mustJSON(cur), mustJSON(w)) {
			if err := expectOK(rc.doJSON(ctx, http.MethodPost, "/control/clients/update", map[string]any{
				"name": w.Name,
				"data": w,
			}, nil)); err != nil {
				return err
			}
		}
	}

	for name := range remoteByName {
		if _, keep := wantNames[name]; !keep {
			if err := expectOK(rc.doJSON(ctx, http.MethodPost, "/control/clients/delete", map[string]string{
				"name": name,
			}, nil)); err != nil {
				return err
			}
		}
	}

	return nil
}

func listLocalPersistentClientsJSON() []*clientJSON {
	var out []*clientJSON
	if globalContext.clients.storage == nil {
		return out
	}

	globalContext.clients.lock.Lock()
	defer globalContext.clients.lock.Unlock()

	globalContext.clients.storage.RangeByName(func(c *client.Persistent) bool {
		out = append(out, clientToJSON(c))
		return true
	})

	return out
}

type dhcpLeaseJSON struct {
	MAC      string `json:"mac"`
	IP       string `json:"ip"`
	Hostname string `json:"hostname"`
}

type dhcpStatusJSON struct {
	StaticLeases []dhcpLeaseJSON `json:"static_leases"`
}

func syncStaticLeasesStep(
	ctx context.Context,
	client *replicaClient,
	continueOnError bool,
	summary *replicaSyncSummary,
) bool {
	if globalContext.dhcpServer == nil {
		return true
	}

	leases := globalContext.dhcpServer.Leases()
	var status dhcpStatusJSON
	if err := expectOK(client.doJSON(ctx, http.MethodGet, "/control/dhcp/status", nil, &status)); err != nil {
		summary.SectionsFailed = append(summary.SectionsFailed, "dhcp_static_leases")
		summary.Err = errors.Join(summary.Err, fmt.Errorf("dhcp_static_leases: %w", err))
		return continueOnError
	}

	leaseKey := func(mac, ip string) string { return strings.ToLower(mac) + "|" + ip }
	wantMap := make(map[string]dhcpLeaseJSON)
	for _, l := range leases {
		if !l.IsStatic {
			continue
		}
		item := dhcpLeaseJSON{
			MAC:      l.HWAddr.String(),
			IP:       l.IP.String(),
			Hostname: l.Hostname,
		}
		wantMap[leaseKey(item.MAC, item.IP)] = item
	}

	remoteMap := make(map[string]dhcpLeaseJSON, len(status.StaticLeases))
	for _, r := range status.StaticLeases {
		k := leaseKey(r.MAC, r.IP)
		remoteMap[k] = r
		if w, keep := wantMap[k]; !keep || w.Hostname != r.Hostname {
			if err := expectOK(client.doJSON(ctx, http.MethodPost, "/control/dhcp/remove_static_lease", r, nil)); err != nil {
				summary.SectionsFailed = append(summary.SectionsFailed, "dhcp_static_leases")
				summary.Err = errors.Join(summary.Err, fmt.Errorf("dhcp_static_leases: %w", err))
				return continueOnError
			}
			delete(remoteMap, k)
		}
	}

	for k, w := range wantMap {
		if _, exists := remoteMap[k]; !exists {
			if err := expectOK(client.doJSON(ctx, http.MethodPost, "/control/dhcp/add_static_lease", w, nil)); err != nil {
				summary.SectionsFailed = append(summary.SectionsFailed, "dhcp_static_leases")
				summary.Err = errors.Join(summary.Err, fmt.Errorf("dhcp_static_leases: %w", err))
				return continueOnError
			}
		}
	}

	summary.SectionsSynced = append(summary.SectionsSynced, "dhcp_static_leases")
	return true
}

func syncThemeREST(ctx context.Context, rc *replicaClient, gen *exportGeneralConfig) error {
	var prof map[string]any
	if err := expectOK(rc.doJSON(ctx, http.MethodGet, "/control/profile", nil, &prof)); err != nil {
		return err
	}
	if gen.Language != "" {
		prof["language"] = gen.Language
	} else if curLang, _ := prof["language"].(string); curLang == "" {
		prof["language"] = "en"
	}
	if gen.Theme != "" {
		prof["theme"] = gen.Theme
	}

	return expectOK(rc.doJSON(ctx, http.MethodPut, "/control/profile/update", prof, nil))
}
