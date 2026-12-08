package home

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/AdguardTeam/AdGuardHome/internal/aghhttp"
)

func (web *webAPI) registerSyncHandlers() {
	web.httpReg.Register(http.MethodGet, "/control/sync/status", web.handleGetSyncStatus)
	web.httpReg.Register(http.MethodPut, "/control/sync/config", web.handlePutSyncConfig)
	web.httpReg.Register(http.MethodPost, "/control/sync/run", web.handlePostSyncRun)
	web.httpReg.Register(http.MethodPost, "/control/sync/test", web.handlePostSyncTest)
	web.httpReg.Register(http.MethodPost, "/control/sync/pair", web.handlePostSyncPair)
	web.httpReg.Register(http.MethodPost, "/control/sync/unpair", web.handlePostSyncUnpair)
	web.httpReg.Register(http.MethodPost, "/control/sync/mesh/pair", web.handleSyncMeshPair)
	web.httpReg.Register(http.MethodPost, "/control/sync/mesh/unpair", web.handleSyncMeshUnpair)
	web.httpReg.Register(http.MethodPost, "/control/sync/mesh/push", web.handleSyncMeshPush)
	web.httpReg.Register(http.MethodGet, "/control/sync/mesh/export", web.handleSyncMeshExport)
	web.httpReg.Register(http.MethodDelete, "/control/sync/history", web.handleDeleteSyncHistory)
	web.httpReg.Register(http.MethodGet, "/control/sync/events", web.handleSyncEvents)
}

type syncStatusResponse struct {
	Config  syncConfig         `json:"config"`
	Status  syncStatusPayload  `json:"status"`
	History []syncHistoryEvent `json:"history"`
}

func inferRequestOriginURL(r *http.Request) string {
	if r == nil || r.Host == "" {
		return ""
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}

	return scheme + "://" + r.Host
}

func (web *webAPI) handleGetSyncStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var redacted syncConfig
	func() {
		config.Lock()
		defer config.Unlock()
		config.Sync.ensureIdentity()
		if config.Sync.NodeName == "" {
			if hn, err := os.Hostname(); err == nil {
				config.Sync.NodeName = hn
			}
		}
		redacted = config.Sync.redactedCopy()
	}()

	var st syncStatusPayload
	var hist []syncHistoryEvent
	if globalContext.syncMgr != nil {
		st = globalContext.syncMgr.Status()
		hist = globalContext.syncMgr.History()
	} else {
		st = syncStatusPayload{ReplicaStates: map[string]*replicaRuntimeState{}}
		hist = []syncHistoryEvent{}
	}

	aghhttp.WriteJSONResponseOK(ctx, web.logger, w, r, syncStatusResponse{
		Config:  redacted,
		Status:  st,
		History: hist,
	})
}

func (web *webAPI) handlePutSyncConfig(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req syncConfig
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024)).Decode(&req)
	if err != nil {
		aghhttp.ErrorAndLog(ctx, web.logger, r, w, http.StatusBadRequest, "json decode: %s", err)
		return
	}

	var prevReplicas []syncReplicaConf
	var prevCfg syncConfig
	func() {
		config.Lock()
		defer config.Unlock()

		config.Sync.ensureIdentity()
		prevCfg = config.Sync.clone()
		prevReplicas = slices.Clone(config.Sync.Replicas)

		req.NodeID = cmp.Or(req.NodeID, config.Sync.NodeID)
		req.MeshToken = config.Sync.MeshToken
		req.LocalURL = cmp.Or(strings.TrimRight(req.LocalURL, "/"), config.Sync.LocalURL, inferRequestOriginURL(r))
		if req.NodeName == "" {
			if config.Sync.NodeName != "" {
				req.NodeName = config.Sync.NodeName
			} else if hn, err := os.Hostname(); err == nil {
				req.NodeName = hn
			}
		}

		prevByID := make(map[string]syncReplicaConf, len(config.Sync.Replicas))
		for _, prev := range config.Sync.Replicas {
			prevByID[prev.ID] = prev
		}

		for i := range req.Replicas {
			if prev, ok := prevByID[req.Replicas[i].ID]; ok {
				if req.Replicas[i].Password == "" {
					req.Replicas[i].Password = prev.Password
				}
				if req.Replicas[i].MeshToken == "" {
					req.Replicas[i].MeshToken = prev.MeshToken
				}
				if req.Replicas[i].PeerNodeID == "" {
					req.Replicas[i].PeerNodeID = prev.PeerNodeID
				}
			}
			req.Replicas[i].HasPassword = false
			req.Replicas[i].HasMeshToken = false
		}
	}()

	req.applyDefaults()
	if err = req.validate(); err != nil {
		aghhttp.ErrorAndLog(ctx, web.logger, r, w, http.StatusUnprocessableEntity, "%s", err)
		return
	}

	// Auto-pair bidirectional mesh peers so reverse sync is immediately active on remote nodes.
	for i := range req.Replicas {
		rep := &req.Replicas[i]
		if !rep.Enabled || !rep.Bidirectional || rep.SyncMode == syncModeStandard {
			continue
		}
		if rep.MeshToken == "" || rep.Username != "" {
			pairCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			peerID, peerTok, pairErr := pairWithMeshPeer(pairCtx, req, *rep)
			cancel()
			if pairErr != nil {
				web.logger.WarnContext(ctx, "mesh auto-pair failed", "peer", rep.URL, "error", pairErr)
				continue
			}
			if peerID != "" {
				rep.PeerNodeID = peerID
			}
			if peerTok != "" {
				rep.MeshToken = peerTok
			}
		}
	}

	func() {
		config.Lock()
		defer config.Unlock()
		config.Sync = req
	}()

	web.confModifier.Apply(ctx)

	// Notify any removed mesh/fork peers so their reverse link clears immediately.
	keepIDs := make(map[string]struct{}, len(req.Replicas))
	keepURLs := make(map[string]struct{}, len(req.Replicas))
	for _, r := range req.Replicas {
		if r.ID != "" {
			keepIDs[r.ID] = struct{}{}
		}
		if u := strings.ToLower(strings.TrimRight(strings.TrimSpace(r.URL), "/")); u != "" {
			keepURLs[u] = struct{}{}
		}
	}
	for _, prev := range prevReplicas {
		normPrevURL := strings.ToLower(strings.TrimRight(strings.TrimSpace(prev.URL), "/"))
		_, keptByID := keepIDs[prev.ID]
		_, keptByURL := keepURLs[normPrevURL]
		if keptByID || (normPrevURL != "" && keptByURL) {
			continue
		}
		if globalContext.syncMgr != nil {
			globalContext.syncMgr.RemovePeerState(prev.ID, prev.PeerNodeID, prev.URL)
		}
		if prev.Bidirectional || prev.MeshToken != "" {
			unpairCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			if unpairErr := unpairMeshPeer(unpairCtx, prevCfg, prev); unpairErr != nil {
				web.logger.WarnContext(ctx, "mesh unpair notification failed", "peer", prev.URL, "error", unpairErr)
			}
			cancel()
		}
	}

	if globalContext.syncMgr != nil {
		globalContext.syncMgr.ReloadSchedule()
		globalContext.syncMgr.Broadcast("sync")
	}

	aghhttp.OK(ctx, web.logger, w)
}

type syncRunRequest struct {
	ReplicaID string `json:"replica_id,omitempty"`
}

func (web *webAPI) handlePostSyncRun(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req syncRunRequest
	if r.Body != nil {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&req)
	}

	if globalContext.syncMgr == nil {
		aghhttp.ErrorAndLog(ctx, web.logger, r, w, http.StatusServiceUnavailable, "sync manager not initialized")
		return
	}

	if inferred := inferRequestOriginURL(r); inferred != "" {
		config.Lock()
		if config.Sync.LocalURL == "" {
			config.Sync.LocalURL = inferred
		}
		config.Unlock()
	}

	status := globalContext.syncMgr.Run(ctx, req.ReplicaID, "manual")
	config.RLock()
	redacted := config.Sync.redactedCopy()
	config.RUnlock()

	aghhttp.WriteJSONResponseOK(ctx, web.logger, w, r, syncStatusResponse{
		Config:  redacted,
		Status:  status,
		History: globalContext.syncMgr.History(),
	})
}

func (web *webAPI) handlePostSyncTest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var rep syncReplicaConf
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&rep)
	if err != nil {
		aghhttp.ErrorAndLog(ctx, web.logger, r, w, http.StatusBadRequest, "json decode: %s", err)
		return
	}

	if rep.ID != "" {
		config.RLock()
		for _, saved := range config.Sync.Replicas {
			if saved.ID == rep.ID {
				if rep.Password == "" {
					rep.Password = saved.Password
				}
				if rep.MeshToken == "" {
					rep.MeshToken = saved.MeshToken
				}
				break
			}
		}
		config.RUnlock()
	}

	probeCtx, cancel := context.WithTimeout(ctx, syncHTTPTimeout)
	defer cancel()

	config.Lock()
	config.Sync.ensureIdentity()
	if config.Sync.LocalURL == "" {
		config.Sync.LocalURL = inferRequestOriginURL(r)
	}
	localCfg := config.Sync.clone()
	config.Unlock()

	res := probeReplica(probeCtx, rep, localCfg)
	aghhttp.WriteJSONResponseOK(ctx, web.logger, w, r, res)
}

func (web *webAPI) handlePostSyncPair(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req syncRunRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&req); err != nil || req.ReplicaID == "" {
		aghhttp.ErrorAndLog(ctx, web.logger, r, w, http.StatusBadRequest, "replica_id required")
		return
	}

	var target syncReplicaConf
	var found bool
	var localCfg syncConfig
	func() {
		config.Lock()
		defer config.Unlock()

		config.Sync.ensureIdentity()
		config.Sync.LocalURL = cmp.Or(config.Sync.LocalURL, inferRequestOriginURL(r))
		if config.Sync.NodeName == "" {
			if hn, err := os.Hostname(); err == nil {
				config.Sync.NodeName = hn
			}
		}

		for i := range config.Sync.Replicas {
			if config.Sync.Replicas[i].ID == req.ReplicaID {
				config.Sync.Replicas[i].Bidirectional = true
				config.Sync.Replicas[i].Enabled = true
				target = config.Sync.Replicas[i]
				found = true
				break
			}
		}
		localCfg = config.Sync.clone()
	}()

	if !found {
		aghhttp.ErrorAndLog(ctx, web.logger, r, w, http.StatusNotFound, "replica not found")
		return
	}

	pairCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	peerID, peerTok, err := pairWithMeshPeer(pairCtx, localCfg, target)
	if err != nil {
		aghhttp.ErrorAndLog(ctx, web.logger, r, w, http.StatusBadGateway, "mesh pair failed: %s", err)
		return
	}
	if peerTok == "" {
		aghhttp.ErrorAndLog(ctx, web.logger, r, w, http.StatusUnprocessableEntity, "target does not support fork mesh pairing")
		return
	}

	func() {
		config.Lock()
		defer config.Unlock()
		for i := range config.Sync.Replicas {
			if config.Sync.Replicas[i].ID == req.ReplicaID {
				config.Sync.Replicas[i].PeerNodeID = peerID
				config.Sync.Replicas[i].MeshToken = peerTok
				break
			}
		}
	}()

	web.confModifier.Apply(ctx)

	var status syncStatusPayload
	var hist []syncHistoryEvent
	if globalContext.syncMgr != nil {
		status = globalContext.syncMgr.Run(ctx, req.ReplicaID, "manual")
		hist = globalContext.syncMgr.History()
	}

	config.RLock()
	redacted := config.Sync.redactedCopy()
	config.RUnlock()

	aghhttp.WriteJSONResponseOK(ctx, web.logger, w, r, syncStatusResponse{
		Config:  redacted,
		Status:  status,
		History: hist,
	})
}

func (web *webAPI) handleSyncMeshPair(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req syncMeshPairReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		aghhttp.ErrorAndLog(ctx, web.logger, r, w, http.StatusBadRequest, "json decode: %s", err)
		return
	}

	if req.PeerURL == "" || req.PeerToken == "" {
		aghhttp.ErrorAndLog(ctx, web.logger, r, w, http.StatusUnprocessableEntity, "peer_url and peer_token required")
		return
	}

	var resp syncMeshPairResp
	func() {
		config.Lock()
		defer config.Unlock()

		config.Sync.ensureIdentity()
		if config.Sync.LocalURL == "" {
			config.Sync.LocalURL = inferRequestOriginURL(r)
		}
		if config.Sync.NodeName == "" {
			if hn, err := os.Hostname(); err == nil {
				config.Sync.NodeName = hn
			}
		}

		peerURL := strings.TrimRight(strings.TrimSpace(req.PeerURL), "/")
		entry := syncReplicaConf{
			ID:            "mesh-" + cmp.Or(req.PeerID, "peer"),
			Name:          cmp.Or(req.PeerName, peerURL),
			URL:           peerURL,
			Bidirectional: req.Bidirectional,
			PeerNodeID:    req.PeerID,
			MeshToken:     req.PeerToken,
			Enabled:       true,
			SyncMode:      syncModeFork,
		}

		replaced := false
		for i, existing := range config.Sync.Replicas {
			if (req.PeerID != "" && existing.PeerNodeID == req.PeerID) ||
				strings.EqualFold(strings.TrimRight(existing.URL, "/"), peerURL) {
				// Preserve local ID and any manually saved credentials while updating mesh link.
				entry.ID = existing.ID
				entry.Username = existing.Username
				entry.Password = existing.Password
				entry.InsecureSkipVerify = existing.InsecureSkipVerify
				config.Sync.Replicas[i] = entry
				replaced = true
				break
			}
		}
		if !replaced {
			config.Sync.Replicas = append(config.Sync.Replicas, entry)
		}

		config.Sync.Enabled = true
		config.Sync.SyncOnConfigChange = true
		if req.Cron != "" {
			config.Sync.Cron = req.Cron
		}
		config.Sync.Features = req.Features
		config.Sync.applyDefaults()

		resp = syncMeshPairResp{
			NodeID:       config.Sync.NodeID,
			NodeName:     config.Sync.NodeName,
			MeshToken:    config.Sync.MeshToken,
			SupportsMesh: true,
		}
	}()

	web.confModifier.Apply(ctx)
	if globalContext.syncMgr != nil {
		globalContext.syncMgr.RecordPeerActivity(
			req.PeerID,
			cmp.Or(req.PeerName, req.PeerURL),
			req.PeerURL,
			"mesh",
			syncModeMesh,
			"paired",
			nil,
			0,
			true,
		)
		globalContext.syncMgr.ReloadSchedule()
	}

	aghhttp.WriteJSONResponseOK(ctx, web.logger, w, r, resp)
}

func (web *webAPI) handleSyncMeshExport(w http.ResponseWriter, r *http.Request) {
	if globalContext.syncMgr != nil {
		globalContext.syncMgr.RecordPeerFromRequest(r, "mesh", syncModeMesh, "paired", nil, 0, false)
	}
	aghhttp.WriteJSONResponseOK(r.Context(), web.logger, w, r, buildExportConfig())
}

func (web *webAPI) handleSyncMeshPush(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	start := time.Now()

	var req syncMeshPushReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024*1024)).Decode(&req); err != nil {
		aghhttp.ErrorAndLog(ctx, web.logger, r, w, http.StatusBadRequest, "json decode: %s", err)
		return
	}

	if req.Snapshot == nil {
		aghhttp.ErrorAndLog(ctx, web.logger, r, w, http.StatusBadRequest, "missing snapshot")
		return
	}

	config.RLock()
	localNodeID := config.Sync.NodeID
	localFeatures := config.Sync.Features
	config.RUnlock()

	if localNodeID != "" && slices.Contains(req.Visited, localNodeID) {
		aghhttp.WriteJSONResponseOK(ctx, web.logger, w, r, syncMeshPushResp{Status: "loop_skipped"})
		return
	}

	baseline := buildExportConfig()
	effFeatures := req.Features
	// Respect local node disablement for infrastructure-sensitive sections (DHCP/ACME/TLS).
	if !localFeatures.DHCPServerConfig {
		effFeatures.DHCPServerConfig = false
	}
	if !localFeatures.TLS {
		effFeatures.TLS = false
	}
	if !localFeatures.ACME {
		effFeatures.ACME = false
	}

	merged := buildReplicaExport(req.Snapshot, baseline, effFeatures)
	normBase := *baseline
	normBase.Version = exportFormatVersion
	normBase.Sync = nil
	if bytes.Equal(mustJSON(merged), mustJSON(&normBase)) {
		aghhttp.WriteJSONResponseOK(ctx, web.logger, w, r, syncMeshPushResp{Status: "unchanged"})
		return
	}

	snapForHash := *merged
	snapForHash.Sync = nil
	sum := sha256.Sum256(mustJSON(&snapForHash))
	newHash := hex.EncodeToString(sum[:])

	warnings, err := web.applyExportSnapshot(ctx, web.logger, merged, func() {
		if globalContext.syncMgr != nil {
			globalContext.syncMgr.RecordSnapshotHash(newHash)
		}
	})
	if err != nil {
		aghhttp.ErrorAndLog(ctx, web.logger, r, w, http.StatusInternalServerError, "applying mesh snapshot: %s", err)
		return
	}

	durMs := time.Since(start).Milliseconds()
	sections := listEnabledFeatureNames(effFeatures)
	if globalContext.syncMgr != nil {
		globalContext.syncMgr.RecordPeerActivity(
			req.SenderID,
			req.SenderName,
			strings.TrimSpace(r.Header.Get(syncPeerURLHeader)),
			"mesh",
			syncModeMesh,
			"success",
			sections,
			durMs,
			true,
		)

		nextVisited := slices.Clone(req.Visited)
		if req.SenderID != "" && !slices.Contains(nextVisited, req.SenderID) {
			nextVisited = append(nextVisited, req.SenderID)
		}
		if localNodeID != "" && !slices.Contains(nextVisited, localNodeID) {
			nextVisited = append(nextVisited, localNodeID)
		}
		globalContext.syncMgr.Broadcast("all")
		// Forward to any other paired mesh nodes beyond sender without blocking this response.
		go globalContext.syncMgr.RunWithVisited(context.Background(), "", "mesh_relay", nextVisited)
	}

	aghhttp.WriteJSONResponseOK(ctx, web.logger, w, r, syncMeshPushResp{
		Status:   "ok",
		Warnings: warnings,
	})
}

type syncUnpairRequest struct {
	ReplicaID  string `json:"replica_id,omitempty"`
	PeerNodeID string `json:"peer_node_id,omitempty"`
	PeerURL    string `json:"peer_url,omitempty"`
}

// handlePostSyncUnpair disconnects 2-way mesh pairing for a configured replica
// (preserving the replica entry for easy 1-click reconnect) or clears a
// tracked inbound peer.
func (web *webAPI) handlePostSyncUnpair(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req syncUnpairRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		aghhttp.ErrorAndLog(ctx, web.logger, r, w, http.StatusBadRequest, "json decode: %s", err)
		return
	}

	if req.ReplicaID == "" && req.PeerNodeID == "" && req.PeerURL == "" {
		aghhttp.ErrorAndLog(ctx, web.logger, r, w, http.StatusBadRequest, "replica_id or peer identifier required")
		return
	}

	var target syncReplicaConf
	var found bool
	var localCfg syncConfig
	if req.ReplicaID != "" {
		func() {
			config.Lock()
			defer config.Unlock()
			localCfg = config.Sync.clone()
			for i := range config.Sync.Replicas {
				if config.Sync.Replicas[i].ID == req.ReplicaID {
					target = config.Sync.Replicas[i]
					config.Sync.Replicas[i].Bidirectional = false
					config.Sync.Replicas[i].MeshToken = ""
					found = true
					break
				}
			}
		}()

		if !found {
			aghhttp.ErrorAndLog(ctx, web.logger, r, w, http.StatusNotFound, "replica not found")
			return
		}

		unpairCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		if err := unpairMeshPeer(unpairCtx, localCfg, target); err != nil {
			web.logger.WarnContext(ctx, "mesh unpair peer call failed", "peer", target.URL, "error", err)
		}
		cancel()

		web.confModifier.Apply(ctx)

		if globalContext.syncMgr != nil {
			globalContext.syncMgr.RemovePeerState("", target.PeerNodeID, target.URL)
			globalContext.syncMgr.ReloadSchedule()
		}
	} else if globalContext.syncMgr != nil {
		globalContext.syncMgr.RemovePeerState("", req.PeerNodeID, req.PeerURL)
	}

	web.handleGetSyncStatus(w, r)
}

// handleSyncMeshUnpair handles an incoming mutual-unpair request from a peer,
// deleting auto-paired mesh entries or disabling 2-way mesh on matching peers.
func (web *webAPI) handleSyncMeshUnpair(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req syncMeshUnpairReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		aghhttp.ErrorAndLog(ctx, web.logger, r, w, http.StatusBadRequest, "json decode: %s", err)
		return
	}

	normPeerURL := strings.ToLower(strings.TrimRight(strings.TrimSpace(req.PeerURL), "/"))
	var clearedRepIDs []string
	var changed bool

	func() {
		config.Lock()
		defer config.Unlock()

		kept := make([]syncReplicaConf, 0, len(config.Sync.Replicas))
		for _, rep := range config.Sync.Replicas {
			repURL := strings.ToLower(strings.TrimRight(strings.TrimSpace(rep.URL), "/"))
			matchID := req.PeerID != "" && rep.PeerNodeID == req.PeerID
			matchURL := normPeerURL != "" && repURL == normPeerURL
			if !matchID && !matchURL {
				kept = append(kept, rep)
				continue
			}

			changed = true
			if strings.HasPrefix(rep.ID, "mesh-") && rep.Username == "" {
				clearedRepIDs = append(clearedRepIDs, rep.ID)
				continue
			}

			rep.Bidirectional = false
			rep.MeshToken = ""
			kept = append(kept, rep)
		}
		config.Sync.Replicas = kept
	}()

	if changed {
		web.confModifier.Apply(ctx)
	}

	if globalContext.syncMgr != nil {
		if len(clearedRepIDs) > 0 {
			for _, id := range clearedRepIDs {
				globalContext.syncMgr.RemovePeerState(id, req.PeerID, req.PeerURL)
			}
		} else {
			globalContext.syncMgr.RemovePeerState("", req.PeerID, req.PeerURL)
		}
		globalContext.syncMgr.ReloadSchedule()
	}

	aghhttp.OK(ctx, web.logger, w)
}

type syncHistoryDeleteRequest struct {
	Timestamp string `json:"timestamp,omitempty"`
	ReplicaID string `json:"replica_id,omitempty"`
}

func (web *webAPI) handleDeleteSyncHistory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req syncHistoryDeleteRequest
	if r.Body != nil {
		err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024)).Decode(&req)
		if err != nil && err != io.EOF {
			aghhttp.ErrorAndLog(ctx, web.logger, r, w, http.StatusBadRequest, "json decode: %s", err)
			return
		}
	}

	if globalContext.syncMgr != nil {
		globalContext.syncMgr.ClearHistory(req.Timestamp, req.ReplicaID)
	}

	web.handleGetSyncStatus(w, r)
}

func (web *webAPI) handleSyncEvents(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	if globalContext.syncMgr == nil {
		aghhttp.ErrorAndLog(ctx, web.logger, r, w, http.StatusServiceUnavailable, "sync manager not initialized")
		return
	}

	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	ch, unsubscribe := globalContext.syncMgr.Subscribe()
	defer unsubscribe()

	_, _ = fmt.Fprint(w, "event: sync\ndata: {\"topic\":\"init\"}\n\n")
	if err := rc.Flush(); err != nil {
		return
	}

	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case topic := <-ch:
			_, _ = fmt.Fprintf(w, "event: sync\ndata: %s\n\n", mustJSON(struct {
				Topic string `json:"topic"`
			}{Topic: topic}))
			if err := rc.Flush(); err != nil {
				return
			}
		case <-ticker.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			if err := rc.Flush(); err != nil {
				return
			}
		case <-ctx.Done():
			return
		}
	}
}
