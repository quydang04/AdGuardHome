package home

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AdguardTeam/golibs/logutil/slogutil"
)

const (
	syncHistoryLimit       = 30
	syncConfigDebounce     = 4 * time.Second
	syncStartupWarmupDelay = 2 * time.Second
)

type replicaRuntimeState struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	URL            string   `json:"url"`
	State          string   `json:"state"` // "idle" | "syncing" | "success" | "unchanged" | "partial" | "error"
	ModeUsed       string   `json:"mode_used,omitempty"`
	RemoteVersion  string   `json:"remote_version,omitempty"`
	LastSyncAt     string   `json:"last_sync_at,omitempty"`
	DurationMs     int64    `json:"duration_ms,omitempty"`
	SectionsSynced []string `json:"sections_synced,omitempty"`
	SectionsFailed []string `json:"sections_failed,omitempty"`
	LastError      string   `json:"last_error,omitempty"`
}

type syncHistoryEvent struct {
	Timestamp      string   `json:"timestamp"`
	ReplicaID      string   `json:"replica_id"`
	ReplicaName    string   `json:"replica_name"`
	Trigger        string   `json:"trigger"` // "manual" | "cron" | "startup" | "config_change"
	State          string   `json:"state"`
	ModeUsed       string   `json:"mode_used,omitempty"`
	DurationMs     int64    `json:"duration_ms"`
	SectionsSynced []string `json:"sections_synced,omitempty"`
	SectionsFailed []string `json:"sections_failed,omitempty"`
	Error          string   `json:"error,omitempty"`
}

type inboundPeerState struct {
	NodeID     string   `json:"node_id"`
	Name       string   `json:"name"`
	URL        string   `json:"url"`
	Direction  string   `json:"direction"` // "mesh" | "inbound"
	ModeUsed   string   `json:"mode_used,omitempty"`
	State      string   `json:"state"`
	LastSeenAt string   `json:"last_seen_at"`
	DurationMs int64    `json:"duration_ms,omitempty"`
	Sections   []string `json:"sections,omitempty"`
}

type syncStatusPayload struct {
	Revision      uint64                          `json:"revision"`
	Running       bool                            `json:"running"`
	LastRunAt     string                          `json:"last_run_at,omitempty"`
	NextRunAt     string                          `json:"next_run_at,omitempty"`
	ReplicaStates map[string]*replicaRuntimeState `json:"replica_states"`
	InboundPeers  map[string]*inboundPeerState    `json:"inbound_peers,omitempty"`
}

type syncManager struct {
	logger   *slog.Logger
	snapshot func() *exportConfig

	mu             sync.RWMutex
	revision       uint64
	running        bool
	lastRunAt      time.Time
	lastOriginHash string
	states         map[string]*replicaRuntimeState
	inboundPeers   map[string]*inboundPeerState
	history        []syncHistoryEvent
	subs           map[chan string]struct{}
	debounceTimer  *time.Timer

	runMu    sync.Mutex
	wakeCh   chan struct{}
	stopOnce sync.Once
	stopCh   chan struct{}
}

func newSyncManager(logger *slog.Logger, snapshotFn func() *exportConfig) *syncManager {
	return &syncManager{
		logger:       logger.With(slogutil.KeyPrefix, "sync"),
		snapshot:     snapshotFn,
		states:       map[string]*replicaRuntimeState{},
		inboundPeers: map[string]*inboundPeerState{},
		history:      []syncHistoryEvent{},
		subs:         map[chan string]struct{}{},
		wakeCh:       make(chan struct{}, 1),
		stopCh:       make(chan struct{}),
	}
}

func (m *syncManager) Start(ctx context.Context) {
	go m.loop(ctx)

	config.RLock()
	enabled := config.Sync.Enabled
	runOnStart := config.Sync.RunOnStart
	hasReplicas := len(config.Sync.Replicas) > 0
	config.RUnlock()

	if enabled && runOnStart && hasReplicas {
		go func() {
			t := time.NewTimer(syncStartupWarmupDelay)
			defer t.Stop()
			select {
			case <-t.C:
				m.Run(ctx, "", "startup")
			case <-m.stopCh:
			}
		}()
	}
}

func (m *syncManager) Stop() {
	m.stopOnce.Do(func() {
		m.mu.Lock()
		if m.debounceTimer != nil {
			m.debounceTimer.Stop()
			m.debounceTimer = nil
		}
		m.mu.Unlock()
		close(m.stopCh)
	})
}

func (m *syncManager) ReloadSchedule() {
	select {
	case m.wakeCh <- struct{}{}:
	default:
	}
}

// notifyLocked bumps the state revision and wakes all SSE subscribers with
// topic ("sync" or "all").  Caller must hold m.mu.
func (m *syncManager) notifyLocked(topic string) {
	m.revision++
	for ch := range m.subs {
		select {
		case ch <- topic:
		default:
			// Keep channel non-blocking; if a subscriber falls behind, replace any
			// queued "sync" notification with "all" so full refreshes aren't lost.
			if topic == "all" {
				select {
				case <-ch:
				default:
				}
				select {
				case ch <- topic:
				default:
				}
			}
		}
	}
}

// Subscribe registers an SSE listener channel for real-time sync updates.
func (m *syncManager) Subscribe() (ch <-chan string, cancel func()) {
	c := make(chan string, 8)
	m.mu.Lock()
	if m.subs == nil {
		m.subs = map[chan string]struct{}{}
	}
	m.subs[c] = struct{}{}
	m.mu.Unlock()

	return c, func() {
		m.mu.Lock()
		delete(m.subs, c)
		m.mu.Unlock()
	}
}

// Broadcast notifies connected UI clients of a state change ("sync" or "all").
func (m *syncManager) Broadcast(topic string) {
	if topic == "" {
		topic = "sync"
	}
	m.mu.Lock()
	m.notifyLocked(topic)
	m.mu.Unlock()
}

// RemovePeerState clears runtime state and inbound tracking for an unpaired or
// deleted peer and broadcasts an update to UI subscribers.
func (m *syncManager) RemovePeerState(repID, peerNodeID, peerURL string) {
	normURL := strings.TrimRight(strings.TrimSpace(peerURL), "/")

	m.mu.Lock()
	if repID != "" {
		delete(m.states, repID)
	}
	for k, v := range m.inboundPeers {
		matchID := peerNodeID != "" && (k == peerNodeID || v.NodeID == peerNodeID)
		matchURL := normURL != "" && (strings.EqualFold(k, normURL) || strings.EqualFold(v.URL, normURL))
		if matchID || matchURL {
			delete(m.inboundPeers, k)
		}
	}
	m.notifyLocked("sync")
	m.mu.Unlock()
}

// ClearHistory removes either a matching entry (when timestamp or replicaID is
// provided) or all recorded sync history events, then notifies SSE subscribers.
func (m *syncManager) ClearHistory(timestamp, replicaID string) {
	m.mu.Lock()
	if timestamp == "" && replicaID == "" {
		m.history = []syncHistoryEvent{}
	} else {
		filtered := m.history[:0]
		for _, ev := range m.history {
			matchTS := timestamp == "" || ev.Timestamp == timestamp
			matchRep := replicaID == "" || ev.ReplicaID == replicaID
			if matchTS && matchRep {
				continue
			}
			filtered = append(filtered, ev)
		}
		m.history = filtered
	}
	m.notifyLocked("sync")
	m.mu.Unlock()
}

// NotifyConfigChanged schedules a debounced sync run when local configuration
// changes and SyncOnConfigChange is enabled.
func (m *syncManager) NotifyConfigChanged() {
	config.RLock()
	enabled := config.Sync.Enabled
	onChange := config.Sync.SyncOnConfigChange
	hasReplicas := len(config.Sync.Replicas) > 0
	config.RUnlock()

	if !enabled || !onChange || !hasReplicas || m.snapshot == nil {
		return
	}

	snap := m.snapshot()
	if snap == nil {
		return
	}
	// Hash snapshot excluding Sync section itself so editing sync settings alone
	// doesn't re-trigger unnecessary replica pushes.
	snapCopy := *snap
	snapCopy.Sync = nil
	sum := sha256.Sum256(mustJSON(&snapCopy))
	hashHex := hex.EncodeToString(sum[:])

	m.mu.Lock()
	defer m.mu.Unlock()

	if hashHex == m.lastOriginHash {
		return
	}
	m.lastOriginHash = hashHex

	if m.debounceTimer != nil {
		m.debounceTimer.Stop()
	}
	m.debounceTimer = time.AfterFunc(syncConfigDebounce, func() {
		select {
		case <-m.stopCh:
			return
		default:
		}
		m.Run(context.Background(), "", "config_change")
	})
}

func (m *syncManager) loop(ctx context.Context) {
	for {
		cfg := m.readSyncConfig()
		var timerC <-chan time.Time
		var timer *time.Timer

		if cfg.Enabled && cfg.Cron != "" {
			if sched, err := parseCronSchedule(cfg.Cron); err == nil {
				if next, ok := sched.nextAfter(time.Now()); ok {
					waitDur := max(time.Until(next), time.Second)
					timer = time.NewTimer(waitDur)
					timerC = timer.C
				}
			}
		}

		select {
		case <-m.stopCh:
			if timer != nil {
				timer.Stop()
			}
			return
		case <-m.wakeCh:
			if timer != nil {
				timer.Stop()
			}
		case <-timerC:
			m.Run(ctx, "", "cron")
		}
	}
}

func (m *syncManager) readSyncConfig() syncConfig {
	config.RLock()
	defer config.RUnlock()

	return config.Sync.clone()
}

func (m *syncManager) CurrentSnapshotHash() string {
	if m.snapshot == nil {
		return ""
	}
	snap := m.snapshot()
	if snap == nil {
		return ""
	}
	snapCopy := *snap
	snapCopy.Sync = nil
	sum := sha256.Sum256(mustJSON(&snapCopy))

	return hex.EncodeToString(sum[:])
}

func (m *syncManager) RecordSnapshotHash(hashHex string) {
	if hashHex == "" {
		return
	}
	m.mu.Lock()
	m.lastOriginHash = hashHex
	m.mu.Unlock()
}

func (m *syncManager) RecordInboundEvent(senderID, senderName, state string, sections []string, durMs int64) {
	nowStr := time.Now().UTC().Format(time.RFC3339)
	name := cmp.Or(senderName, senderID, "Peer")

	ev := syncHistoryEvent{
		Timestamp:      nowStr,
		ReplicaID:      senderID,
		ReplicaName:    name,
		Trigger:        "mesh_inbound",
		State:          state,
		ModeUsed:       syncModeMesh,
		DurationMs:     durMs,
		SectionsSynced: sections,
	}

	m.mu.Lock()
	m.history = append([]syncHistoryEvent{ev}, m.history...)
	if len(m.history) > syncHistoryLimit {
		m.history = m.history[:syncHistoryLimit]
	}
	m.lastRunAt = time.Now()
	m.mu.Unlock()
}

func (m *syncManager) RecordPeerActivity(
	peerID, peerName, peerURL, direction, modeUsed, state string,
	sections []string,
	durMs int64,
	addHistory bool,
) {
	key := cmp.Or(peerID, strings.TrimRight(strings.TrimSpace(peerURL), "/"), peerName)
	if key == "" {
		return
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	name := cmp.Or(peerName, peerURL, peerID)

	m.mu.Lock()
	prev := m.inboundPeers[key]
	if prev != nil {
		if peerURL == "" {
			peerURL = prev.URL
		}
		if name == "" || name == peerID {
			name = prev.Name
		}
		if len(sections) == 0 {
			sections = prev.Sections
		}
	}
	m.inboundPeers[key] = &inboundPeerState{
		NodeID:     peerID,
		Name:       name,
		URL:        strings.TrimRight(strings.TrimSpace(peerURL), "/"),
		Direction:  direction,
		ModeUsed:   modeUsed,
		State:      state,
		LastSeenAt: nowStr,
		DurationMs: durMs,
		Sections:   sections,
	}
	if addHistory {
		trig := "mesh_inbound"
		if direction == "inbound" {
			trig = "fork_inbound"
		}
		ev := syncHistoryEvent{
			Timestamp:      nowStr,
			ReplicaID:      key,
			ReplicaName:    name,
			Trigger:        trig,
			State:          state,
			ModeUsed:       modeUsed,
			DurationMs:     durMs,
			SectionsSynced: sections,
		}
		m.history = append([]syncHistoryEvent{ev}, m.history...)
		if len(m.history) > syncHistoryLimit {
			m.history = m.history[:syncHistoryLimit]
		}
		m.lastRunAt = time.Now()
	}
	m.notifyLocked("sync")
	m.mu.Unlock()
}

func (m *syncManager) RecordPeerFromRequest(
	r *http.Request,
	direction, modeUsed, state string,
	sections []string,
	durMs int64,
	addHistory bool,
) {
	if r == nil {
		return
	}
	peerID := strings.TrimSpace(r.Header.Get(syncPeerIDHeader))
	peerName := strings.TrimSpace(r.Header.Get(syncPeerNameHeader))
	peerURL := strings.TrimSpace(r.Header.Get(syncPeerURLHeader))
	if peerID == "" && peerURL == "" && peerName == "" {
		return
	}
	m.RecordPeerActivity(peerID, peerName, peerURL, direction, modeUsed, state, sections, durMs, addHistory)
}

// Run executes synchronization across all enabled replicas (or only replicaID
// if non-empty) and returns a snapshot of the results.
func (m *syncManager) Run(ctx context.Context, replicaID, trigger string) syncStatusPayload {
	return m.RunWithVisited(ctx, replicaID, trigger, nil)
}

// RunWithVisited executes synchronization skipping any node already present in
// visited to prevent cycles in multi-node mesh topologies.
func (m *syncManager) RunWithVisited(
	ctx context.Context,
	replicaID, trigger string,
	visited []string,
) syncStatusPayload {
	m.runMu.Lock()
	defer m.runMu.Unlock()

	func() {
		config.Lock()
		defer config.Unlock()
		config.Sync.ensureIdentity()
	}()

	cfg := m.readSyncConfig()
	var origin *exportConfig
	if m.snapshot != nil {
		origin = m.snapshot()
	} else {
		origin = &exportConfig{Version: exportFormatVersion}
	}

	snapCopy := *origin
	snapCopy.Sync = nil
	sum := sha256.Sum256(mustJSON(&snapCopy))

	chainVisited := slices.Clone(visited)
	if cfg.NodeID != "" && !slices.Contains(chainVisited, cfg.NodeID) {
		chainVisited = append(chainVisited, cfg.NodeID)
	}

	var targets []syncReplicaConf
	for _, r := range cfg.Replicas {
		if replicaID != "" && r.ID != replicaID {
			continue
		}
		if replicaID == "" && !r.Enabled {
			continue
		}
		if r.PeerNodeID != "" && slices.Contains(visited, r.PeerNodeID) {
			continue
		}
		targets = append(targets, r)
	}

	m.mu.Lock()
	m.running = true
	m.lastOriginHash = hex.EncodeToString(sum[:])
	for _, t := range targets {
		m.states[t.ID] = &replicaRuntimeState{
			ID:    t.ID,
			Name:  t.Name,
			URL:   t.URL,
			State: "syncing",
		}
	}
	m.mu.Unlock()

	now := time.Now()
	for _, t := range targets {
		start := time.Now()
		if t.Bidirectional && t.MeshToken == "" && cfg.LocalURL != "" {
			if peerID, peerTok, pairErr := pairWithMeshPeer(ctx, cfg, t); pairErr == nil && peerTok != "" {
				t.PeerNodeID = peerID
				t.MeshToken = peerTok
				func() {
					config.Lock()
					defer config.Unlock()
					for i := range config.Sync.Replicas {
						if config.Sync.Replicas[i].ID == t.ID {
							config.Sync.Replicas[i].PeerNodeID = peerID
							config.Sync.Replicas[i].MeshToken = peerTok
							break
						}
					}
				}()
			}
		}

		res := syncReplica(ctx, origin, t, cfg, chainVisited)
		dur := time.Since(start).Milliseconds()

		state := "success"
		errMsg := ""
		switch {
		case res.Err != nil && len(res.SectionsSynced) > 0:
			state = "partial"
			errMsg = res.Err.Error()
		case res.Err != nil:
			state = "error"
			errMsg = res.Err.Error()
		case res.Unchanged:
			state = "unchanged"
		}

		rt := &replicaRuntimeState{
			ID:             t.ID,
			Name:           t.Name,
			URL:            t.URL,
			State:          state,
			ModeUsed:       res.ModeUsed,
			RemoteVersion:  res.Version,
			LastSyncAt:     time.Now().UTC().Format(time.RFC3339),
			DurationMs:     dur,
			SectionsSynced: res.SectionsSynced,
			SectionsFailed: res.SectionsFailed,
			LastError:      errMsg,
		}

		ev := syncHistoryEvent{
			Timestamp:      rt.LastSyncAt,
			ReplicaID:      t.ID,
			ReplicaName:    t.Name,
			Trigger:        trigger,
			State:          state,
			ModeUsed:       res.ModeUsed,
			DurationMs:     dur,
			SectionsSynced: res.SectionsSynced,
			SectionsFailed: res.SectionsFailed,
			Error:          errMsg,
		}

		m.mu.Lock()
		m.states[t.ID] = rt
		m.history = append([]syncHistoryEvent{ev}, m.history...)
		if len(m.history) > syncHistoryLimit {
			m.history = m.history[:syncHistoryLimit]
		}
		m.mu.Unlock()

		m.logger.InfoContext(
			ctx,
			"replica sync completed",
			"replica", t.Name,
			"url", t.URL,
			"trigger", trigger,
			"state", state,
			"mode", res.ModeUsed,
			"duration_ms", dur,
		)
	}

	m.mu.Lock()
	m.running = false
	m.lastRunAt = now
	m.notifyLocked("sync")
	m.mu.Unlock()

	return m.Status()
}

func (m *syncManager) Status() syncStatusPayload {
	cfg := m.readSyncConfig()

	m.mu.RLock()
	defer m.mu.RUnlock()

	statesCopy := make(map[string]*replicaRuntimeState, len(m.states))
	for k, v := range m.states {
		c := *v
		statesCopy[k] = &c
	}

	inboundCopy := make(map[string]*inboundPeerState, len(m.inboundPeers))
	for k, v := range m.inboundPeers {
		c := *v
		inboundCopy[k] = &c
	}

	out := syncStatusPayload{
		Revision:      m.revision,
		Running:       m.running,
		ReplicaStates: statesCopy,
		InboundPeers:  inboundCopy,
	}
	if !m.lastRunAt.IsZero() {
		out.LastRunAt = m.lastRunAt.UTC().Format(time.RFC3339)
	}
	if cfg.Enabled && cfg.Cron != "" {
		if sched, err := parseCronSchedule(cfg.Cron); err == nil {
			if next, ok := sched.nextAfter(time.Now()); ok {
				out.NextRunAt = next.UTC().Format(time.RFC3339)
			}
		}
	}

	return out
}

func (m *syncManager) History() []syncHistoryEvent {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]syncHistoryEvent, len(m.history))
	copy(out, m.history)
	return out
}
