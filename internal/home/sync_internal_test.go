package home

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AdguardTeam/AdGuardHome/internal/filtering"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseCronSchedule(t *testing.T) {
	t.Parallel()

	s, err := parseCronSchedule("*/10 * * * *")
	require.NoError(t, err)

	base := time.Date(2026, 5, 1, 12, 3, 0, 0, time.UTC)
	next, ok := s.nextAfter(base)
	require.True(t, ok)
	assert.Equal(t, time.Date(2026, 5, 1, 12, 10, 0, 0, time.UTC), next)

	_, err = parseCronSchedule("* * *")
	assert.Error(t, err)
}

func TestSessionCookieNameForRequest(t *testing.T) {
	t.Parallel()

	rDefault := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/control/login", nil)
	assert.Equal(t, sessionCookieName, sessionCookieNameForRequest(rDefault))

	r80 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:80/control/login", nil)
	assert.Equal(t, sessionCookieName, sessionCookieNameForRequest(r80))

	r3001 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3001/control/login", nil)
	assert.Equal(t, "agh_session_3001", sessionCookieNameForRequest(r3001))
}

func TestMeshAutoPairAndPush(t *testing.T) {
	t.Parallel()

	var pairCalled atomic.Bool
	var pushCalled atomic.Bool
	var capturedPair syncMeshPairReq
	var capturedPush syncMeshPushReq

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/control/sync/mesh/pair":
			pairCalled.Store(true)
			require.NoError(t, json.NewDecoder(r.Body).Decode(&capturedPair))
			_ = json.NewEncoder(w).Encode(syncMeshPairResp{
				NodeID:       "node-b",
				NodeName:     "Node B",
				MeshToken:    "tok-b-secret",
				SupportsMesh: true,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/control/sync/mesh/export":
			assert.Equal(t, "tok-b-secret", r.Header.Get(syncMeshTokenHeader))
			_ = json.NewEncoder(w).Encode(&exportConfig{Version: exportFormatVersion})
		case r.Method == http.MethodPost && r.URL.Path == "/control/sync/mesh/push":
			pushCalled.Store(true)
			assert.Equal(t, "tok-b-secret", r.Header.Get(syncMeshTokenHeader))
			require.NoError(t, json.NewDecoder(r.Body).Decode(&capturedPush))
			_ = json.NewEncoder(w).Encode(syncMeshPushResp{Status: "ok"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	localCfg := syncConfig{
		Enabled:   true,
		NodeID:    "node-a",
		NodeName:  "Node A",
		LocalURL:  "http://127.0.0.1:80",
		MeshToken: "tok-a-secret",
		Features:  defaultSyncFeatures(),
	}
	rep := syncReplicaConf{
		ID:            "rep-b",
		Name:          "Node B",
		URL:           srv.URL,
		Username:      "admin",
		Password:      "secret",
		Bidirectional: true,
		Enabled:       true,
		SyncMode:      syncModeAuto,
	}

	peerID, peerTok, err := pairWithMeshPeer(context.Background(), localCfg, rep)
	require.NoError(t, err)
	assert.True(t, pairCalled.Load())
	assert.Equal(t, "node-b", peerID)
	assert.Equal(t, "tok-b-secret", peerTok)
	assert.Equal(t, "http://127.0.0.1:80", capturedPair.PeerURL)
	assert.Equal(t, "tok-a-secret", capturedPair.PeerToken)

	rep.PeerNodeID = peerID
	rep.MeshToken = peerTok
	origin := &exportConfig{
		Version: exportFormatVersion,
		Filtering: &exportFilteringConfig{
			Enabled:  true,
			Rewrites: []*exportRewrite{{Domain: "mesh.local", Answer: "10.0.0.5", Enabled: true}},
		},
	}

	res := syncReplica(context.Background(), origin, rep, localCfg, []string{"node-a"})
	require.NoError(t, err)
	require.NoError(t, res.Err)
	assert.True(t, pushCalled.Load())
	assert.Equal(t, syncModeMesh, res.ModeUsed)
	assert.Equal(t, "node-a", capturedPush.SenderID)
	assert.Contains(t, capturedPush.Visited, "node-a")
}

func TestBuildReplicaExport_SelectiveFeatures(t *testing.T) {
	t.Parallel()

	origin := &exportConfig{
		Version: exportFormatVersion,
		General: &exportGeneralConfig{Language: "vi", Theme: "dark"},
		DNS: &exportDNSConfig{
			UpstreamDNS:   []string{"https://dns.nextdns.io/abc"},
			AllowedClients: []string{"192.168.1.10"},
			BindHosts:     []netip.Addr{netip.MustParseAddr("192.168.1.2")},
			Port:          53,
		},
		Notifications: &exportNotificationsConfig{
			Telegram: &exportTelegramConfig{Enabled: true, ChatID: "12345"},
		},
		Sync: &syncConfig{Enabled: true},
	}

	baseline := &exportConfig{
		Version: exportFormatVersion,
		DNS: &exportDNSConfig{
			UpstreamDNS:    []string{"1.1.1.1"},
			AllowedClients: []string{"10.0.0.1"},
			BindHosts:      []netip.Addr{netip.MustParseAddr("192.168.1.3")},
			Port:           5353,
		},
	}

	features := defaultSyncFeatures()
	features.DNSAccessLists = false
	features.Notifications = true

	merged := buildReplicaExport(origin, baseline, features)
	assert.Nil(t, merged.Sync)
	require.NotNil(t, merged.DNS)
	assert.Equal(t, []string{"https://dns.nextdns.io/abc"}, merged.DNS.UpstreamDNS)
	// Disabled DNSAccessLists must preserve replica's existing allowlist.
	assert.Equal(t, []string{"10.0.0.1"}, merged.DNS.AllowedClients)
	// Replica listener bind hosts/port are preserved.
	assert.Equal(t, []netip.Addr{netip.MustParseAddr("192.168.1.3")}, merged.DNS.BindHosts)
	assert.Equal(t, uint16(5353), merged.DNS.Port)
	// Fork extension notifications synced when enabled.
	require.NotNil(t, merged.Notifications)
	assert.Equal(t, "12345", merged.Notifications.Telegram.ChatID)
}

func TestSyncReplica_ForkAndStandardModes(t *testing.T) {
	t.Parallel()

	origin := &exportConfig{
		Version: exportFormatVersion,
		General: &exportGeneralConfig{Language: "vi", Theme: "dark"},
		DNS: &exportDNSConfig{
			UpstreamDNS:   []string{"https://dns.nextdns.io/abc"},
			AllowedClients: []string{"192.168.1.1"},
		},
		Filtering: &exportFilteringConfig{
			Enabled:          true,
			FilteringEnabled: true,
			Interval:         24,
			UserRules:        []string{"||ads.example.com^"},
			Rewrites: []*exportRewrite{
				{Domain: "nas.lan", Answer: "192.168.1.50", Enabled: true},
			},
			BlockedServices: &filtering.BlockedServices{IDs: []string{"tiktok"}},
		},
		Notifications: &exportNotificationsConfig{
			Telegram: &exportTelegramConfig{Enabled: true, ChatID: "999"},
		},
	}

	t.Run("fork_mode_and_idempotency", func(t *testing.T) {
		var storedSnapshot exportConfig
		storedSnapshot.Version = exportFormatVersion
		var importHits atomic.Int32

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/control/status":
				_ = json.NewEncoder(w).Encode(replicaStatusResp{Version: "v1.0.41", Running: true})
			case r.Method == http.MethodGet && r.URL.Path == "/control/settings/export":
				_ = json.NewEncoder(w).Encode(&storedSnapshot)
			case r.Method == http.MethodPost && r.URL.Path == "/control/settings/import":
				importHits.Add(1)
				require.NoError(t, json.NewDecoder(r.Body).Decode(&storedSnapshot))
				w.WriteHeader(http.StatusOK)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		rep := syncReplicaConf{
			ID:       "r1",
			Name:     "Backup",
			URL:      srv.URL,
			Enabled:  true,
			SyncMode: syncModeAuto,
		}

		res := syncReplica(context.Background(), origin, rep, syncConfig{
			Features:        defaultSyncFeatures(),
			ContinueOnError: true,
		}, nil)
		require.NoError(t, res.Err)
		assert.Equal(t, syncModeFork, res.ModeUsed)
		assert.False(t, res.Unchanged)
		assert.Equal(t, int32(1), importHits.Load())
		require.NotNil(t, storedSnapshot.Notifications)
		assert.Equal(t, "999", storedSnapshot.Notifications.Telegram.ChatID)

		// Second run with unchanged config should detect idempotency and skip POST import.
		res2 := syncReplica(context.Background(), origin, rep, syncConfig{
			Features:        defaultSyncFeatures(),
			ContinueOnError: true,
		}, nil)
		require.NoError(t, res2.Err)
		assert.True(t, res2.Unchanged)
		assert.Equal(t, int32(1), importHits.Load())
	})

	t.Run("standard_rest_fallback", func(t *testing.T) {
		var hitDNSConfig atomic.Bool
		var hitAccess atomic.Bool
		var hitRewriteAdd atomic.Bool
		var hitServices atomic.Bool

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/control/status":
				_ = json.NewEncoder(w).Encode(replicaStatusResp{Version: "v0.107.0", Running: true})
			case "/control/settings/export":
				w.WriteHeader(http.StatusNotFound)
			case "/control/dns_config":
				hitDNSConfig.Store(true)
			case "/control/access/set":
				hitAccess.Store(true)
			case "/control/filtering/status":
				_ = json.NewEncoder(w).Encode(remoteFilteringStatus{})
			case "/control/rewrite/list":
				_ = json.NewEncoder(w).Encode([]remoteRewriteEntry{})
			case "/control/rewrite/add":
				hitRewriteAdd.Store(true)
			case "/control/blocked_services/update":
				hitServices.Store(true)
			default:
				w.WriteHeader(http.StatusOK)
			}
		}))
		defer srv.Close()

		rep := syncReplicaConf{
			ID:       "r2",
			Name:     "Stock",
			URL:      srv.URL,
			Enabled:  true,
			SyncMode: syncModeAuto,
		}

		f := defaultSyncFeatures()
		f.ProtectionStatus = false
		f.Clients = false
		f.QueryLogConfig = false
		f.StatsConfig = false
		f.DHCPStaticLeases = false
		f.Theme = false

		res := syncReplica(context.Background(), origin, rep, syncConfig{
			Features:        f,
			ContinueOnError: true,
		}, nil)
		require.NoError(t, res.Err)
		assert.Equal(t, syncModeStandard, res.ModeUsed)
		assert.True(t, hitDNSConfig.Load())
		assert.True(t, hitAccess.Load())
		assert.True(t, hitRewriteAdd.Load())
		assert.True(t, hitServices.Load())
	})
}

func TestSyncManagerEventsAndRemoval(t *testing.T) {
	t.Parallel()

	mgr := newSyncManager(slog.Default(), nil)
	ch, unsub := mgr.Subscribe()
	defer unsub()

	mgr.RecordPeerActivity("node-peer-1", "Peer 1", "http://localhost:3001", "mesh", syncModeMesh, "success", []string{"filters"}, 12, true)
	mgr.RecordPeerActivity("node-peer-2", "Peer 2", "http://localhost:3002", "inbound", syncModeFork, "success", []string{"rewrites"}, 8, true)

	select {
	case topic := <-ch:
		assert.Equal(t, "sync", topic)
	case <-time.After(time.Second):
		t.Fatal("expected SSE notification on RecordPeerActivity")
	}
	<-ch

	st := mgr.Status()
	assert.Len(t, st.InboundPeers, 2)
	assert.Len(t, mgr.History(), 2)
	prevRev := st.Revision

	// Removing peer 1 clears matching inboundPeer entry and bumps revision.
	mgr.RemovePeerState("", "node-peer-1", "http://localhost:3001")
	st = mgr.Status()
	assert.Len(t, st.InboundPeers, 1)
	assert.Greater(t, st.Revision, prevRev)
	<-ch

	// Clear single history entry by timestamp.
	hist := mgr.History()
	require.Len(t, hist, 2)
	mgr.ClearHistory(hist[0].Timestamp, hist[0].ReplicaID)
	assert.Len(t, mgr.History(), 1)
	<-ch

	// Clear all remaining history.
	mgr.ClearHistory("", "")
	assert.Empty(t, mgr.History())
	<-ch

	mgr.Broadcast("all")
	select {
	case topic := <-ch:
		assert.Equal(t, "all", topic)
	case <-time.After(time.Second):
		t.Fatal("expected SSE notification on Broadcast(all)")
	}
}

func TestUnpairMeshPeer(t *testing.T) {
	t.Parallel()

	var gotToken string
	var gotBody syncMeshUnpairReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/control/sync/mesh/unpair" {
			gotToken = r.Header.Get(syncMeshTokenHeader)
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	localCfg := syncConfig{
		NodeID:   "node-local",
		LocalURL: "http://localhost:80",
	}
	rep := syncReplicaConf{
		ID:        "r1",
		URL:       srv.URL,
		MeshToken: "secret-mesh-tok",
	}

	err := unpairMeshPeer(context.Background(), localCfg, rep)
	require.NoError(t, err)
	assert.Equal(t, "secret-mesh-tok", gotToken)
	assert.Equal(t, "node-local", gotBody.PeerID)
	assert.Equal(t, "http://localhost:80", gotBody.PeerURL)
}

func TestProbeReplicaMeshToken(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(syncMeshTokenHeader) != "mesh-tok-123" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/control/status":
			_ = json.NewEncoder(w).Encode(replicaStatusResp{Version: "v0.108.0", Running: true})
		case "/control/sync/mesh/export":
			_ = json.NewEncoder(w).Encode(exportConfig{Version: exportFormatVersion})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	res := probeReplica(context.Background(), syncReplicaConf{
		ID:        "mesh-peer",
		URL:       srv.URL,
		MeshToken: "mesh-tok-123",
	})
	assert.Empty(t, res.Error)
	assert.True(t, res.Reachable)
	assert.True(t, res.SupportsForkSync)
	assert.Equal(t, "v0.108.0", res.Version)
}
