import React, { useCallback, useEffect, useRef, useState } from 'react';
import { useDispatch } from 'react-redux';
import { useTranslation } from 'react-i18next';
import ReactModal from 'react-modal';
import classNames from 'classnames';

import Card from '../../ui/Card';
import PageTitle from '../../ui/PageTitle';
import Loading from '../../ui/Loading';
import CustomDropdownSelect from '../../ui/CustomDropdownSelect';
import { Checkbox } from '../../ui/Controls/Checkbox';
import { confirmDialog } from '../../ui/ConfirmModal';
import apiClient from '../../../api/Api';
import { addErrorToast, addSuccessToast } from '../../../actions/toasts';
import './ClusterSync.css';

export interface SyncFeatures {
    general_settings: boolean;
    protection_status: boolean;
    querylog_config: boolean;
    stats_config: boolean;
    clients: boolean;
    services: boolean;
    filters: boolean;
    rewrites: boolean;
    dns_server_config: boolean;
    dns_access_lists: boolean;
    dhcp_server_config: boolean;
    dhcp_static_leases: boolean;
    theme: boolean;
    notifications: boolean;
    acme: boolean;
    tls: boolean;
}

export interface SyncReplica {
    id: string;
    name: string;
    url: string;
    username: string;
    password?: string;
    has_password?: boolean;
    bidirectional: boolean;
    peer_node_id?: string;
    has_mesh_token?: boolean;
    insecure_skip_verify: boolean;
    enabled: boolean;
    auto_setup: boolean;
    sync_mode: 'auto' | 'fork' | 'standard';
}

interface SyncConfig {
    enabled: boolean;
    node_id?: string;
    node_name?: string;
    local_url?: string;
    cron: string;
    run_on_start: boolean;
    sync_on_config_change: boolean;
    continue_on_error: boolean;
    features: SyncFeatures;
    replicas: SyncReplica[];
}

interface ReplicaState {
    id: string;
    name: string;
    url: string;
    state: string;
    mode_used?: string;
    remote_version?: string;
    last_sync_at?: string;
    duration_ms?: number;
    sections_synced?: string[];
    sections_failed?: string[];
    last_error?: string;
}

interface SyncHistoryEvent {
    timestamp: string;
    replica_id: string;
    replica_name: string;
    trigger: string;
    state: string;
    mode_used?: string;
    duration_ms: number;
    sections_synced?: string[];
    sections_failed?: string[];
    error?: string;
}

interface InboundPeerState {
    node_id: string;
    name: string;
    url: string;
    direction: 'mesh' | 'inbound';
    mode_used?: string;
    state: string;
    last_seen_at: string;
    duration_ms?: number;
    sections?: string[];
}

interface SyncStatus {
    revision?: number;
    running: boolean;
    last_run_at?: string;
    next_run_at?: string;
    replica_states: Record<string, ReplicaState>;
    inbound_peers?: Record<string, InboundPeerState>;
}

const DEFAULT_FEATURES: SyncFeatures = {
    general_settings: true,
    protection_status: true,
    querylog_config: true,
    stats_config: true,
    clients: true,
    services: true,
    filters: true,
    rewrites: true,
    dns_server_config: true,
    dns_access_lists: true,
    dhcp_server_config: false,
    dhcp_static_leases: true,
    theme: true,
    notifications: true,
    acme: false,
    tls: false,
};

const STANDARD_FEATURE_KEYS: (keyof SyncFeatures)[] = [
    'protection_status',
    'dns_server_config',
    'dns_access_lists',
    'filters',
    'rewrites',
    'services',
    'clients',
    'dhcp_server_config',
    'dhcp_static_leases',
    'querylog_config',
    'stats_config',
    'general_settings',
    'theme',
];

const FORK_FEATURE_KEYS: (keyof SyncFeatures)[] = ['notifications', 'acme', 'tls'];

const EMPTY_REPLICA: SyncReplica = {
    id: '',
    name: '',
    url: 'http://',
    username: '',
    password: '',
    has_password: false,
    bidirectional: true,
    has_mesh_token: false,
    insecure_skip_verify: false,
    enabled: true,
    auto_setup: false,
    sync_mode: 'auto',
};

const formatIsoTime = (iso?: string) => {
    if (!iso) {
        return '—';
    }
    try {
        return new Date(iso).toLocaleString();
    } catch {
        return iso;
    }
};

const stateBadgeClass = (state?: string) => {
    switch (state) {
        case 'success':
            return 'sync-badge sync-badge--success';
        case 'unchanged':
            return 'sync-badge sync-badge--unchanged';
        case 'partial':
            return 'sync-badge sync-badge--partial';
        case 'error':
            return 'sync-badge sync-badge--error';
        default:
            return 'sync-badge sync-badge--neutral';
    }
};

const ClusterSync = () => {
    const { t } = useTranslation();
    const dispatch = useDispatch();

    const [loading, setLoading] = useState(true);
    const [saving, setSaving] = useState(false);
    const [syncing, setSyncing] = useState(false);
    const [testingId, setTestingId] = useState<string | null>(null);
    const [pairingId, setPairingId] = useState<string | null>(null);
    const [unpairingId, setUnpairingId] = useState<string | null>(null);
    const [clearingHistory, setClearingHistory] = useState(false);
    const [sseConnected, setSseConnected] = useState(true);

    const [config, setConfig] = useState<SyncConfig>({
        enabled: false,
        cron: '*/10 * * * *',
        run_on_start: true,
        sync_on_config_change: true,
        continue_on_error: true,
        features: DEFAULT_FEATURES,
        replicas: [],
    });
    const [status, setStatus] = useState<SyncStatus>({ running: false, replica_states: {} });
    const [history, setHistory] = useState<SyncHistoryEvent[]>([]);

    const [modalOpen, setModalOpen] = useState(false);
    const [editingIndex, setEditingIndex] = useState<number | null>(null);
    const [draftReplica, setDraftReplica] = useState<SyncReplica>(EMPTY_REPLICA);
    const [probeResult, setProbeResult] = useState<any>(null);
    const dirtyRef = useRef(false);

    const updateLocalConfig = useCallback((updater: SyncConfig | ((prev: SyncConfig) => SyncConfig)) => {
        dirtyRef.current = true;
        setConfig(updater);
    }, []);

    const applyServerConfig = useCallback((serverCfg: SyncConfig) => {
        const originFallback = typeof window !== 'undefined' ? window.location.origin : '';
        const serverReplicas = Array.isArray(serverCfg.replicas) ? serverCfg.replicas : [];
        if (!dirtyRef.current) {
            setConfig({
                ...serverCfg,
                local_url: serverCfg.local_url || originFallback,
                features: { ...DEFAULT_FEATURES, ...(serverCfg.features || {}) },
                replicas: serverReplicas,
            });
            return;
        }
        // Keep unsaved local form edits intact while still reflecting live server peer/replica changes.
        setConfig((prev) => ({
            ...prev,
            node_id: serverCfg.node_id || prev.node_id,
            local_url: prev.local_url || serverCfg.local_url || originFallback,
            replicas: serverReplicas,
        }));
    }, []);

    const formatSyncError = useCallback(
        (error: unknown): string => {
            let raw = (error instanceof Error ? error.message : String(error ?? ''))
                .replace(/^Error:\s*/i, '')
                .trim();
            // Unwrap "control/... | actual detail | 502" format thrown by Api.makeRequest.
            const pipeParts = raw.split('|').map((p) => p.trim());
            if (pipeParts.length >= 2 && pipeParts[0].includes('control/')) {
                raw = pipeParts[1] || pipeParts[pipeParts.length - 1] || raw;
            }
            if (!raw) {
                return t('sync_unreachable', 'Target server is unreachable');
            }
            const lower = raw.toLowerCase();
            if (lower.includes('401') || lower.includes('unauthorized')) {
                return t(
                    'sync_err_unauthorized',
                    'Authentication failed (HTTP 401) — check credentials or re-pair Mesh',
                );
            }
            if (lower.includes('403') || lower.includes('forbidden')) {
                return t('sync_err_forbidden', 'Access denied (HTTP 403)');
            }
            if (
                lower.includes('connection refused') ||
                lower.includes('actively refused') ||
                lower.includes('dial tcp')
            ) {
                return t('sync_err_conn_refused', 'Connection refused — target server may be offline');
            }
            if (lower.includes('no such host') || lower.includes('lookup ')) {
                return t('sync_err_dns', 'Cannot resolve target server hostname');
            }
            if (lower.includes('x509:') || lower.includes('tls:') || lower.includes('certificate')) {
                return t(
                    'sync_err_tls',
                    'TLS/SSL certificate verification failed (try enabling Skip TLS verification)',
                );
            }
            if (lower.includes('deadline exceeded') || lower.includes('timeout')) {
                return t('sync_err_timeout', 'Connection timed out');
            }
            if (lower.includes('404') || lower.includes('does not support /control/settings/export')) {
                return t(
                    'sync_err_not_found_endpoint',
                    'Target server does not support this sync endpoint (HTTP 404)',
                );
            }
            if (lower.includes('does not support fork mesh')) {
                return t('sync_err_no_mesh_support', 'Target server does not support 2-Way Mesh pairing');
            }
            if (lower.includes('replica not found')) {
                return t('sync_err_replica_not_found', 'Replica node not found');
            }
            if (lower.includes('cron')) {
                return t('sync_err_invalid_cron', 'Invalid cron schedule format (5 fields required)');
            }
            if (lower.includes('network error') || lower.includes('failed to fetch')) {
                return t('sync_err_network', 'Network error — cannot reach AdGuard Home backend');
            }
            const httpMatch = raw.match(/\bHTTP\s+(\d{3})\b/i) || raw.match(/\((\d{3})\)/);
            if (httpMatch) {
                return t('sync_err_server', 'Remote server returned HTTP {{status}}', {
                    status: httpMatch[1],
                });
            }
            return raw;
        },
        [t],
    );

    const loadStatus = useCallback(async () => {
        try {
            const res = await apiClient.getSyncStatus();
            if (res?.config) {
                applyServerConfig(res.config);
            }
            if (res?.status) {
                setStatus(res.status);
            }
            if (Array.isArray(res?.history)) {
                setHistory(res.history);
            }
        } catch (error) {
            dispatch(addErrorToast({ error: formatSyncError(error) }));
        } finally {
            setLoading(false);
        }
    }, [applyServerConfig, dispatch, formatSyncError]);

    useEffect(() => {
        loadStatus();
        const timer = setInterval(() => {
            loadStatus();
        }, 15000);

        const onRealtimeUpdate = () => {
            loadStatus();
        };
        const onSseState = (ev: Event) => {
            const custom = ev as CustomEvent<{ connected?: boolean }>;
            if (typeof custom.detail?.connected === 'boolean') {
                setSseConnected(custom.detail.connected);
            }
        };

        window.addEventListener('agh:sync-updated', onRealtimeUpdate);
        window.addEventListener('agh:sync-sse-state', onSseState);

        return () => {
            clearInterval(timer);
            window.removeEventListener('agh:sync-updated', onRealtimeUpdate);
            window.removeEventListener('agh:sync-sse-state', onSseState);
        };
    }, [loadStatus]);

    const handlePairMesh = async (replicaId: string, idx?: number) => {
        setPairingId(replicaId);
        try {
            const res = await apiClient.pairSyncReplica(replicaId);
            dirtyRef.current = false;
            if (res?.config) {
                applyServerConfig(res.config);
            }
            if (res?.status) {
                setStatus(res.status);
            }
            if (Array.isArray(res?.history)) {
                setHistory(res.history);
            }
            dispatch(addSuccessToast(t('sync_mesh_paired_toast', '2-Way Mesh paired and synced')));
        } catch (error) {
            dispatch(addErrorToast({ error: formatSyncError(error) }));
            const repIdx = idx ?? config.replicas.findIndex((r) => r.id === replicaId);
            if (repIdx >= 0 && !config.replicas[repIdx].username && !config.replicas[repIdx].has_password) {
                setEditingIndex(repIdx);
                setDraftReplica({ ...config.replicas[repIdx], bidirectional: true, password: '' });
                setProbeResult(null);
                setModalOpen(true);
            }
        } finally {
            setPairingId(null);
        }
    };

    const handleUnpairMesh = async (rep: SyncReplica) => {
        setUnpairingId(rep.id);
        try {
            const res = await apiClient.unpairSyncReplica({ replica_id: rep.id });
            dirtyRef.current = false;
            if (res?.config) {
                applyServerConfig(res.config);
            }
            if (res?.status) {
                setStatus(res.status);
            }
            if (Array.isArray(res?.history)) {
                setHistory(res.history);
            }
            dispatch(addSuccessToast(t('sync_mesh_unpaired_toast', '2-Way Mesh disconnected')));
        } catch (error) {
            dispatch(addErrorToast({ error: formatSyncError(error) }));
        } finally {
            setUnpairingId(null);
        }
    };

    const handleUnpairInbound = async (peer: InboundPeerState) => {
        const key = peer.node_id || peer.url;
        setUnpairingId(key);
        try {
            const res = await apiClient.unpairSyncReplica({
                peer_node_id: peer.node_id,
                peer_url: peer.url,
            });
            if (res?.status) {
                setStatus(res.status);
            }
            if (Array.isArray(res?.history)) {
                setHistory(res.history);
            }
            dispatch(addSuccessToast(t('sync_mesh_unpaired_toast', '2-Way Mesh disconnected')));
        } catch (error) {
            dispatch(addErrorToast({ error: formatSyncError(error) }));
        } finally {
            setUnpairingId(null);
        }
    };

    const handleClearAllHistory = async () => {
        const confirmed = await confirmDialog({
            message: t('sync_confirm_clear_history', 'Clear all synchronization history entries?'),
            confirmText: t('sync_clear_history', 'Clear all'),
            cancelText: t('cancel', 'Cancel'),
            variant: 'danger',
        });
        if (!confirmed) {
            return;
        }
        setClearingHistory(true);
        try {
            const res = await apiClient.clearSyncHistory();
            if (Array.isArray(res?.history)) {
                setHistory(res.history);
            } else {
                setHistory([]);
            }
            if (res?.status) {
                setStatus(res.status);
            }
            dispatch(addSuccessToast(t('sync_history_cleared_toast', 'Sync history cleared')));
        } catch (error) {
            dispatch(addErrorToast({ error: formatSyncError(error) }));
        } finally {
            setClearingHistory(false);
        }
    };

    const handleDeleteHistoryItem = async (ev: SyncHistoryEvent) => {
        try {
            const res = await apiClient.clearSyncHistory({
                timestamp: ev.timestamp,
                replica_id: ev.replica_id,
            });
            if (Array.isArray(res?.history)) {
                setHistory(res.history);
            }
            if (res?.status) {
                setStatus(res.status);
            }
            dispatch(addSuccessToast(t('sync_history_entry_deleted_toast', 'History entry removed')));
        } catch (error) {
            dispatch(addErrorToast({ error: formatSyncError(error) }));
        }
    };

    const saveConfig = async (nextConfig: SyncConfig) => {
        setSaving(true);
        try {
            await apiClient.setSyncConfig(nextConfig);
            dirtyRef.current = false;
            dispatch(addSuccessToast('config_successfully_saved'));
            await loadStatus();
        } catch (error) {
            dispatch(addErrorToast({ error: formatSyncError(error) }));
        } finally {
            setSaving(false);
        }
    };

    const handleRunSync = async (replicaId?: string) => {
        setSyncing(true);
        try {
            const res = await apiClient.runSync(replicaId);
            if (res?.status) {
                setStatus(res.status);
            }
            if (Array.isArray(res?.history)) {
                setHistory(res.history);
            }
            dispatch(addSuccessToast(t('sync_completed_toast', 'Sync run completed')));
        } catch (error) {
            dispatch(addErrorToast({ error: formatSyncError(error) }));
        } finally {
            setSyncing(false);
        }
    };

    const handleTestReplica = async (rep: SyncReplica, inlineOnly = false) => {
        const key = rep.id || rep.url;
        setTestingId(key);
        setProbeResult(null);
        try {
            const res = await apiClient.testSyncReplica(rep);
            setProbeResult(res);
            if (!inlineOnly) {
                if (res?.reachable) {
                    dispatch(
                        addSuccessToast(
                            t('sync_probe_ok', 'Connected ({{version}}, {{mode}})', {
                                version: res.needs_install
                                    ? t('sync_needs_setup', 'Needs setup')
                                    : res.version || 'AdGuard Home',
                                mode: res.supports_fork_sync
                                    ? t('sync_probe_mode_fork', 'Mesh / Fork Snapshot')
                                    : t('sync_probe_mode_standard', 'Standard REST'),
                            }),
                        ),
                    );
                } else {
                    dispatch(
                        addErrorToast({
                            error: t('sync_probe_fail', 'Connection check failed: {{reason}}', {
                                reason: formatSyncError(
                                    res?.error || t('sync_unreachable', 'Target server is unreachable'),
                                ),
                            }),
                        }),
                    );
                }
            }
        } catch (error) {
            const msg = formatSyncError(error);
            if (inlineOnly) {
                setProbeResult({ reachable: false, error: msg });
            } else {
                dispatch(
                    addErrorToast({
                        error: t('sync_probe_fail', 'Connection check failed: {{reason}}', {
                            reason: msg,
                        }),
                    }),
                );
            }
        } finally {
            setTestingId(null);
        }
    };

    const openAddReplica = () => {
        setEditingIndex(null);
        setDraftReplica({
            ...EMPTY_REPLICA,
            id: `replica-${Date.now().toString(36)}`,
        });
        setProbeResult(null);
        setModalOpen(true);
    };

    const openEditReplica = (idx: number) => {
        setEditingIndex(idx);
        setDraftReplica({ ...config.replicas[idx], password: '' });
        setProbeResult(null);
        setModalOpen(true);
    };

    const openPairFromInbound = (peer: InboundPeerState) => {
        setEditingIndex(null);
        setDraftReplica({
            ...EMPTY_REPLICA,
            id: `replica-${Date.now().toString(36)}`,
            name: peer.name || peer.url,
            url: peer.url || 'http://',
            peer_node_id: peer.node_id,
            bidirectional: true,
            sync_mode: 'fork',
        });
        setProbeResult(null);
        setModalOpen(true);
    };

    const handleSaveDraftReplica = async (e: React.FormEvent) => {
        e.preventDefault();
        const cleaned: SyncReplica = {
            ...draftReplica,
            name: draftReplica.name.trim() || draftReplica.url.trim(),
            url: draftReplica.url.trim().replace(/\/+$/, ''),
        };

        const nextReplicas = [...config.replicas];
        if (editingIndex === null) {
            nextReplicas.push(cleaned);
        } else {
            nextReplicas[editingIndex] = cleaned;
        }

        const nextConfig = { ...config, replicas: nextReplicas };
        setConfig(nextConfig);
        setModalOpen(false);
        await saveConfig(nextConfig);
    };

    const handleDeleteReplica = async (idx: number) => {
        const rep = config.replicas[idx];
        const confirmed = await confirmDialog({
            message: t('sync_confirm_delete_replica', 'Remove replica "{{name}}"?', { name: rep.name || rep.url }),
            confirmText: t('delete', 'Delete'),
            cancelText: t('cancel', 'Cancel'),
            variant: 'danger',
        });
        if (!confirmed) {
            return;
        }
        const nextReplicas = config.replicas.filter((_, i) => i !== idx);
        const nextConfig = { ...config, replicas: nextReplicas };
        setConfig(nextConfig);
        await saveConfig(nextConfig);
    };

    const setAllFeatures = (checked: boolean) => {
        const updated: SyncFeatures = { ...config.features };
        STANDARD_FEATURE_KEYS.forEach((k) => {
            updated[k] = checked;
        });
        updateLocalConfig({ ...config, features: updated });
    };

    const cronPresets = [
        { value: '', label: t('sync_cron_manual', 'Manual / On-change only') },
        { value: '*/5 * * * *', label: t('sync_cron_5m', 'Every 5 minutes (*/5 * * * *)') },
        { value: '*/10 * * * *', label: t('sync_cron_10m', 'Every 10 minutes (*/10 * * * *)') },
        { value: '*/30 * * * *', label: t('sync_cron_30m', 'Every 30 minutes (*/30 * * * *)') },
        { value: '0 * * * *', label: t('sync_cron_1h', 'Hourly (0 * * * *)') },
        { value: '0 3 * * *', label: t('sync_cron_daily', 'Daily at 03:00 (0 3 * * *)') },
    ];

    const featureLabel = (key: keyof SyncFeatures): string =>
        t(`sync_feature_${key}`, key.replace(/_/g, ' '));

    const stateLabel = (st?: string): string => {
        switch (st) {
            case 'success':
                return t('sync_state_success', 'Success');
            case 'unchanged':
                return t('sync_state_unchanged', 'Unchanged');
            case 'partial':
                return t('sync_state_partial', 'Partial');
            case 'error':
                return t('sync_state_error', 'Error');
            case 'syncing':
                return t('sync_state_syncing', 'Syncing');
            default:
                return st || '—';
        }
    };

    const triggerLabel = (trg?: string): string => {
        switch (trg) {
            case 'manual':
                return t('sync_trigger_manual', 'Manual');
            case 'cron':
                return t('sync_trigger_cron', 'Scheduled');
            case 'startup':
                return t('sync_trigger_startup', 'Startup');
            case 'config_change':
                return t('sync_trigger_config_change', 'Config change');
            case 'mesh_inbound':
                return t('sync_trigger_mesh_inbound', 'Mesh inbound');
            case 'fork_inbound':
                return t('sync_trigger_fork_inbound', 'Inbound sync');
            case 'mesh_relay':
                return t('sync_trigger_mesh_relay', 'Mesh relay');
            default:
                return trg || '—';
        }
    };

    return (
        <>
            <PageTitle title={t('cluster_sync_settings', 'Cluster Sync')} containerClass="sync-page-header-row">
                <div className="sync-page-header-actions">
                    <button
                        type="button"
                        className={classNames('btn btn-outline-primary btn-standard', {
                            'btn-loading': syncing || status.running,
                        })}
                        onClick={() => handleRunSync()}
                        disabled={syncing || status.running || config.replicas.length === 0}>
                        {t('sync_run_now', 'Sync All Now')}
                    </button>
                    <button
                        type="button"
                        className={classNames('btn btn-success btn-standard', { 'btn-loading': saving })}
                        onClick={() => saveConfig(config)}
                        disabled={saving || loading}>
                        {t('save_config', 'Save')}
                    </button>
                </div>
            </PageTitle>

            {loading ? (
                <Loading />
            ) : (
                <div className="content">
                    <div className="row">
                        <div className="col-md-12">
                            <Card
                                title={t('sync_general_title', 'Primary -> Replica Synchronization')}
                                subtitle={t(
                                    'sync_general_subtitle',
                                    'Automatically synchronize rules, DNS, clients, DHCP, notifications, and settings to secondary AdGuard Home nodes (compatible with adguardhome-sync & fork snapshots).',
                                )}
                                bodyType="card-body box-body--settings">
                                <div
                                    className={classNames('sync-master-banner', {
                                        'sync-master-banner--active': config.enabled,
                                    })}>
                                    <Checkbox
                                        name="sync_enabled"
                                        title={t('sync_enable_title', 'Enable cluster synchronization')}
                                        value={config.enabled}
                                        onChange={(val: boolean) => updateLocalConfig({ ...config, enabled: val })}
                                    />
                                    <div className="sync-meta-chips">
                                        <span className="sync-meta-chip">
                                            {t('sync_last_run', 'Last run')}: <strong>{formatIsoTime(status.last_run_at)}</strong>
                                        </span>
                                        <span className="sync-meta-chip">
                                            {t('sync_next_run', 'Next run')}: <strong>{formatIsoTime(status.next_run_at)}</strong>
                                        </span>
                                    </div>
                                </div>

                                <div className="row">
                                    <div className="col-md-6 mb-3">
                                        <label className="form__label" htmlFor="sync-cron-preset">
                                            {t('sync_schedule_preset', 'Sync schedule preset')}
                                        </label>
                                        <CustomDropdownSelect<string>
                                            id="sync-cron-preset"
                                            value={cronPresets.some((p) => p.value === config.cron) ? config.cron : ''}
                                            options={cronPresets}
                                            onChange={(val) => updateLocalConfig({ ...config, cron: val })}
                                        />
                                    </div>
                                    <div className="col-md-6 mb-3">
                                        <label className="form__label" htmlFor="sync-cron-custom">
                                            {t('sync_cron_expr', 'Cron expression (5 fields)')}
                                        </label>
                                        <input
                                            id="sync-cron-custom"
                                            type="text"
                                            className="form-control"
                                            placeholder="*/10 * * * *"
                                            value={config.cron}
                                            onChange={(e) => updateLocalConfig({ ...config, cron: e.target.value })}
                                        />
                                    </div>
                                    <div className="col-md-6 mb-3">
                                        <label className="form__label" htmlFor="sync-node-name">
                                            {t('sync_node_name_label', 'This node name')}
                                        </label>
                                        <input
                                            id="sync-node-name"
                                            type="text"
                                            className="form-control"
                                            placeholder={config.node_id || 'Primary DNS'}
                                            value={config.node_name || ''}
                                            onChange={(e) => updateLocalConfig({ ...config, node_name: e.target.value })}
                                        />
                                    </div>
                                    <div className="col-md-6 mb-3">
                                        <label className="form__label" htmlFor="sync-local-url">
                                            {t('sync_local_url_label', 'This node URL (for reverse Mesh connection)')}
                                        </label>
                                        <input
                                            id="sync-local-url"
                                            type="url"
                                            className="form-control"
                                            placeholder="http://192.168.1.2"
                                            value={config.local_url || ''}
                                            onChange={(e) => updateLocalConfig({ ...config, local_url: e.target.value })}
                                        />
                                    </div>
                                </div>

                                <div className="sync-options-grid">
                                    <div
                                        className={classNames('sync-feature-tile', {
                                            'sync-feature-tile--active': config.sync_on_config_change,
                                        })}>
                                        <Checkbox
                                            name="sync_on_config_change"
                                            title={t('sync_on_change_title', 'Auto-sync on local config change')}
                                            value={config.sync_on_config_change}
                                            onChange={(val: boolean) =>
                                                updateLocalConfig({ ...config, sync_on_config_change: val })
                                            }
                                        />
                                    </div>
                                    <div
                                        className={classNames('sync-feature-tile', {
                                            'sync-feature-tile--active': config.run_on_start,
                                        })}>
                                        <Checkbox
                                            name="run_on_start"
                                            title={t('sync_run_on_start_title', 'Sync automatically on startup')}
                                            value={config.run_on_start}
                                            onChange={(val: boolean) =>
                                                updateLocalConfig({ ...config, run_on_start: val })
                                            }
                                        />
                                    </div>
                                    <div
                                        className={classNames('sync-feature-tile', {
                                            'sync-feature-tile--active': config.continue_on_error,
                                        })}>
                                        <Checkbox
                                            name="continue_on_error"
                                            title={t('sync_continue_on_error_title', 'Continue other sections on error')}
                                            value={config.continue_on_error}
                                            onChange={(val: boolean) =>
                                                updateLocalConfig({ ...config, continue_on_error: val })
                                            }
                                        />
                                    </div>
                                </div>
                            </Card>
                        </div>

                        <div className="col-md-12">
                            {(() => {
                                const inboundList = Object.values(status.inbound_peers || {});
                                const outboundUrls = new Set(
                                    config.replicas.map((r) => (r.url || '').replace(/\/+$/, '').toLowerCase()),
                                );
                                const extraInbounds = inboundList.filter(
                                    (p) => !p.url || !outboundUrls.has(p.url.replace(/\/+$/, '').toLowerCase()),
                                );
                                const totalNodes = 1 + config.replicas.length + extraInbounds.length;
                                const hasAnyPeer = config.replicas.length > 0 || extraInbounds.length > 0;
                                const localUrl =
                                    config.local_url || (typeof window !== 'undefined' ? window.location.origin : '');

                                return (
                                    <Card
                                        title={t('sync_connected_nodes_title', 'Connected Cluster Nodes')}
                                        subtitle={t(
                                            'sync_connected_nodes_subtitle',
                                            'Live view of this node and all outbound/inbound peers currently paired or syncing.',
                                        )}
                                        headerExtra={
                                            <div className="sync-meta-chips">
                                                <span
                                                    className={classNames('sync-realtime-pill', {
                                                        'sync-realtime-pill--offline': !sseConnected,
                                                    })}>
                                                    <span
                                                        className={classNames('sync-live-dot', {
                                                            'sync-live-dot--warn': !sseConnected,
                                                        })}
                                                    />
                                                    {sseConnected
                                                        ? t('sync_realtime_live', 'Realtime live')
                                                        : t('sync_realtime_reconnecting', 'Reconnecting…')}
                                                </span>
                                                <span className="sync-meta-chip">
                                                    {t('sync_nodes_count', '{{count}} nodes', { count: totalNodes })}
                                                </span>
                                            </div>
                                        }
                                        bodyType="card-body box-body--settings">
                                        <div className="sync-topology-local">
                                            <div className="sync-topology-local__identity">
                                                <div className="sync-replica-card__title">
                                                    <span
                                                        className={classNames('sync-live-dot', {
                                                            'sync-live-dot--muted': !config.enabled,
                                                        })}
                                                    />
                                                    <span className="sync-badge sync-badge--success">
                                                        {t('sync_this_node_badge', 'This Node')}
                                                    </span>
                                                    <strong>{config.node_name || config.node_id || 'AdGuard Home'}</strong>
                                                </div>
                                                <div className="sync-replica-card__url">{localUrl}</div>
                                            </div>
                                            <div className="sync-topology-local__meta">
                                                {config.node_id && (
                                                    <span className="sync-node-id-chip" title={config.node_id}>
                                                        {config.node_id}
                                                    </span>
                                                )}
                                                <span
                                                    className={classNames(
                                                        'sync-badge',
                                                        config.enabled ? 'sync-badge--success' : 'sync-badge--neutral',
                                                    )}>
                                                    {config.enabled ? t('enabled', 'Enabled') : t('disabled', 'Disabled')}
                                                </span>
                                            </div>
                                        </div>

                                        {!hasAnyPeer ? (
                                            <div className="text-muted mt-3">
                                                {t(
                                                    'sync_no_connected_nodes',
                                                    'No peers connected yet. Add a replica below or connect another node to this server.',
                                                )}
                                            </div>
                                        ) : (
                                            <>
                                                <div className="sync-topology-bridge">
                                                    <span>{t('sync_hub_bridge', 'Cluster mesh & replication links')}</span>
                                                </div>
                                                <div className="sync-topology-grid">
                                                    {config.replicas.map((rep, idx) => {
                                                        const st = status.replica_states?.[rep.id];
                                                        const inb = inboundList.find(
                                                            (p) =>
                                                                (rep.peer_node_id && p.node_id === rep.peer_node_id) ||
                                                                (p.url &&
                                                                    p.url.replace(/\/+$/, '').toLowerCase() ===
                                                                        (rep.url || '').replace(/\/+$/, '').toLowerCase()),
                                                        );
                                                        const isMesh = Boolean(
                                                            rep.bidirectional &&
                                                                (rep.has_mesh_token || inb?.direction === 'mesh'),
                                                        );
                                                        const wasUnpaired = Boolean(!isMesh && rep.peer_node_id);
                                                        const isTesting = testingId === (rep.id || rep.url);
                                                        const isPairing = pairingId === rep.id;
                                                        const isUnpairing = unpairingId === rep.id;
                                                        const hasError = st?.state === 'error';

                                                        return (
                                                            <div
                                                                key={`topo-out-${rep.id || idx}`}
                                                                className={classNames('sync-topology-node', {
                                                                    'sync-topology-node--mesh': isMesh && !hasError,
                                                                    'sync-topology-node--error': hasError,
                                                                })}>
                                                                <div>
                                                                    <div className="sync-topology-node__head">
                                                                        <div className="sync-topology-node__name-wrap">
                                                                            <span
                                                                                className={classNames('sync-live-dot', {
                                                                                    'sync-live-dot--error': hasError,
                                                                                    'sync-live-dot--warn':
                                                                                        !hasError && !rep.enabled,
                                                                                    'sync-live-dot--muted':
                                                                                        !hasError &&
                                                                                        rep.enabled &&
                                                                                        !isMesh &&
                                                                                        wasUnpaired,
                                                                                })}
                                                                            />
                                                                            <span className="sync-topology-node__name">
                                                                                {rep.name || rep.url}
                                                                            </span>
                                                                        </div>
                                                                        <div className="sync-topology-node__badges">
                                                                            <span
                                                                                className={classNames(
                                                                                    'sync-badge',
                                                                                    isMesh
                                                                                        ? 'sync-badge--success'
                                                                                        : wasUnpaired
                                                                                        ? 'sync-badge--partial'
                                                                                        : 'sync-badge--unchanged',
                                                                                )}>
                                                                                {isMesh
                                                                                    ? t('sync_dir_mesh', '⇄ 2-Way Mesh')
                                                                                    : wasUnpaired
                                                                                    ? t('sync_peer_unpaired_badge', 'Mesh disconnected')
                                                                                    : t('sync_dir_outbound', '→ Outbound')}
                                                                            </span>
                                                                            {st && (
                                                                                <span className={stateBadgeClass(st.state)}>
                                                                                    {stateLabel(st.state)}
                                                                                </span>
                                                                            )}
                                                                        </div>
                                                                    </div>

                                                                    <div className="sync-replica-card__url mt-1">
                                                                        <a
                                                                            href={rep.url}
                                                                            target="_blank"
                                                                            rel="noopener noreferrer">
                                                                            {rep.url}
                                                                        </a>
                                                                    </div>

                                                                    <div className="sync-topology-node__meta mt-2">
                                                                        <span>
                                                                            {t('sync_last_sync_short', 'Last activity')}:{' '}
                                                                            {formatIsoTime(
                                                                                st?.last_sync_at || inb?.last_seen_at,
                                                                            )}
                                                                        </span>
                                                                        {typeof st?.duration_ms === 'number' && (
                                                                            <span>{st.duration_ms} ms</span>
                                                                        )}
                                                                        {rep.peer_node_id && (
                                                                            <span
                                                                                className="sync-node-id-chip"
                                                                                title={rep.peer_node_id}>
                                                                                {rep.peer_node_id}
                                                                            </span>
                                                                        )}
                                                                    </div>

                                                                    {st?.last_error && (
                                                                        <div
                                                                            className="sync-replica-card__error"
                                                                            title={st.last_error}>
                                                                            {formatSyncError(st.last_error)}
                                                                        </div>
                                                                    )}
                                                                </div>

                                                                <div className="sync-topology-node__actions">
                                                                    {isMesh ? (
                                                                        <button
                                                                            type="button"
                                                                            className={classNames(
                                                                                'btn btn-outline-warning btn-sm',
                                                                                { 'btn-loading': isUnpairing },
                                                                            )}
                                                                            onClick={() => handleUnpairMesh(rep)}
                                                                            disabled={isUnpairing || syncing}>
                                                                            {t('sync_unpair_mesh_btn', 'Unpair Mesh')}
                                                                        </button>
                                                                    ) : (
                                                                        <button
                                                                            type="button"
                                                                            className={classNames(
                                                                                'btn btn-outline-success btn-sm',
                                                                                { 'btn-loading': isPairing },
                                                                            )}
                                                                            onClick={() => handlePairMesh(rep.id, idx)}
                                                                            disabled={isPairing || syncing}>
                                                                            {wasUnpaired
                                                                                ? t('sync_reconnect_mesh_btn', 'Reconnect Mesh')
                                                                                : t('sync_pair_mesh_btn', 'Pair Mesh')}
                                                                        </button>
                                                                    )}
                                                                    <button
                                                                        type="button"
                                                                        className="btn btn-outline-primary btn-sm"
                                                                        onClick={() => handleRunSync(rep.id)}
                                                                        disabled={syncing}>
                                                                        {t('sync_now_single', 'Sync')}
                                                                    </button>
                                                                    <button
                                                                        type="button"
                                                                        className={classNames(
                                                                            'btn btn-outline-secondary btn-sm',
                                                                            { 'btn-loading': isTesting },
                                                                        )}
                                                                        onClick={() => handleTestReplica(rep)}
                                                                        disabled={isTesting}>
                                                                        {t('test', 'Test')}
                                                                    </button>
                                                                </div>
                                                            </div>
                                                        );
                                                    })}

                                                    {extraInbounds.map((peer, idx) => {
                                                        const peerKey = peer.node_id || peer.url;
                                                        const isUnpairing = unpairingId === peerKey;
                                                        return (
                                                            <div
                                                                key={`topo-in-${peerKey || idx}`}
                                                                className={classNames('sync-topology-node', {
                                                                    'sync-topology-node--mesh': peer.direction === 'mesh',
                                                                })}>
                                                                <div>
                                                                    <div className="sync-topology-node__head">
                                                                        <div className="sync-topology-node__name-wrap">
                                                                            <span className="sync-live-dot" />
                                                                            <span className="sync-topology-node__name">
                                                                                {peer.name || peer.url || peer.node_id}
                                                                            </span>
                                                                        </div>
                                                                        <div className="sync-topology-node__badges">
                                                                            <span className="sync-badge sync-badge--unchanged">
                                                                                {peer.direction === 'mesh'
                                                                                    ? t('sync_dir_mesh', '⇄ 2-Way Mesh')
                                                                                    : t('sync_dir_inbound', '← Inbound from Peer')}
                                                                            </span>
                                                                            <span className={stateBadgeClass(peer.state)}>
                                                                                {stateLabel(peer.state)}
                                                                            </span>
                                                                        </div>
                                                                    </div>

                                                                    {peer.url && (
                                                                        <div className="sync-replica-card__url mt-1">
                                                                            <a
                                                                                href={peer.url}
                                                                                target="_blank"
                                                                                rel="noopener noreferrer">
                                                                                {peer.url}
                                                                            </a>
                                                                        </div>
                                                                    )}

                                                                    <div className="sync-topology-node__meta mt-2">
                                                                        <span>
                                                                            {t('sync_last_sync_short', 'Last activity')}:{' '}
                                                                            {formatIsoTime(peer.last_seen_at)}
                                                                        </span>
                                                                        {peer.mode_used && (
                                                                            <span className="sync-badge sync-badge--neutral">
                                                                                {peer.mode_used}
                                                                            </span>
                                                                        )}
                                                                        {peer.node_id && (
                                                                            <span
                                                                                className="sync-node-id-chip"
                                                                                title={peer.node_id}>
                                                                                {peer.node_id}
                                                                            </span>
                                                                        )}
                                                                    </div>
                                                                </div>

                                                                <div className="sync-topology-node__actions">
                                                                    {peer.url && (
                                                                        <button
                                                                            type="button"
                                                                            className="btn btn-outline-success btn-sm"
                                                                            onClick={() => openPairFromInbound(peer)}>
                                                                            {t('sync_pair_mesh_btn', 'Pair Mesh')}
                                                                        </button>
                                                                    )}
                                                                    <button
                                                                        type="button"
                                                                        className={classNames(
                                                                            'btn btn-outline-danger btn-sm',
                                                                            { 'btn-loading': isUnpairing },
                                                                        )}
                                                                        onClick={() => handleUnpairInbound(peer)}
                                                                        disabled={isUnpairing}>
                                                                        {t('sync_remove_peer_btn', 'Disconnect')}
                                                                    </button>
                                                                </div>
                                                            </div>
                                                        );
                                                    })}
                                                </div>
                                            </>
                                        )}
                                    </Card>
                                );
                            })()}
                        </div>

                        <div className="col-md-12">
                            <Card
                                title={t('sync_replicas_title', 'Replica Instances')}
                                subtitle={t(
                                    'sync_replicas_subtitle',
                                    'Secondary AdGuard Home servers receiving synchronized configuration.',
                                )}
                                headerExtra={
                                    config.replicas.length > 0 ? (
                                        <button type="button" className="btn btn-success btn-sm" onClick={openAddReplica}>
                                            {t('sync_add_replica', 'Add replica')}
                                        </button>
                                    ) : null
                                }
                                bodyType="card-body box-body--settings">
                                {config.replicas.length === 0 ? (
                                    <div className="sync-empty-replicas">
                                        <div className="sync-empty-replicas__icon" aria-hidden="true">
                                            <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
                                                <polyline points="23 4 23 10 17 10" />
                                                <polyline points="1 20 1 14 7 14" />
                                                <path d="M3.51 9a9 9 0 0 1 14.85-3.36L23 10M1 14l4.64 4.36A9 9 0 0 0 20.49 15" />
                                            </svg>
                                        </div>
                                        <div className="sync-empty-replicas__title">
                                            {t('sync_no_replicas', 'No replica nodes configured yet.')}
                                        </div>
                                        <div className="sync-empty-replicas__desc">
                                            {t(
                                                'sync_replicas_subtitle',
                                                'Secondary AdGuard Home servers receiving synchronized configuration.',
                                            )}
                                        </div>
                                        <button type="button" className="btn btn-success btn-standard mt-1" onClick={openAddReplica}>
                                            {t('sync_add_replica', 'Add replica')}
                                        </button>
                                    </div>
                                ) : (
                                    <div className="sync-replicas-list">
                                        {config.replicas.map((rep, idx) => {
                                            const st = status.replica_states?.[rep.id];
                                            const isTesting = testingId === (rep.id || rep.url);
                                            return (
                                                <div key={rep.id || idx} className="sync-replica-card">
                                                    <div className="sync-replica-card__main">
                                                        <div className="sync-replica-card__title">
                                                            <span>{rep.name || rep.url}</span>
                                                            <span className="sync-badge sync-badge--neutral">
                                                                {st?.mode_used || rep.sync_mode}
                                                            </span>
                                                            {rep.bidirectional && (
                                                                <span className="sync-badge sync-badge--unchanged">
                                                                    {t('sync_bidirectional_badge', '2-Way Mesh')}
                                                                </span>
                                                            )}
                                                            {rep.has_mesh_token && (
                                                                <span className="sync-badge sync-badge--success">
                                                                    {t('sync_paired_badge', 'Paired')}
                                                                </span>
                                                            )}
                                                            {!rep.enabled && (
                                                                <span className="sync-badge sync-badge--neutral">
                                                                    {t('disabled', 'Disabled')}
                                                                </span>
                                                            )}
                                                            {st && (
                                                                <span className={stateBadgeClass(st.state)}>
                                                                    {stateLabel(st.state)}
                                                                </span>
                                                            )}
                                                            {st?.remote_version && (
                                                                <span className="sync-meta-chip">
                                                                    {st.remote_version}
                                                                </span>
                                                            )}
                                                        </div>
                                                        <div className="sync-replica-card__url">{rep.url}</div>
                                                        {st && (
                                                            <div className="sync-replica-card__details">
                                                                <span>{formatIsoTime(st.last_sync_at)}</span>
                                                                {typeof st.duration_ms === 'number' && (
                                                                    <span>· {st.duration_ms} ms</span>
                                                                )}
                                                                {st.sections_synced && st.sections_synced.length > 0 && (
                                                                    <span>
                                                                        · {st.sections_synced.length}{' '}
                                                                        {t('sync_sections_count', 'sections')}
                                                                    </span>
                                                                )}
                                                            </div>
                                                        )}
                                                        {st?.last_error && (
                                                            <div
                                                                className="sync-replica-card__error"
                                                                title={st.last_error}>
                                                                {formatSyncError(st.last_error)}
                                                            </div>
                                                        )}
                                                    </div>

                                                    <div className="sync-actions-row">
                                                        {rep.bidirectional && rep.has_mesh_token ? (
                                                            <button
                                                                type="button"
                                                                className={classNames('btn btn-outline-warning btn-sm', {
                                                                    'btn-loading': unpairingId === rep.id,
                                                                })}
                                                                onClick={() => handleUnpairMesh(rep)}
                                                                disabled={unpairingId === rep.id || syncing}>
                                                                {t('sync_unpair_mesh_btn', 'Unpair Mesh')}
                                                            </button>
                                                        ) : (
                                                            <button
                                                                type="button"
                                                                className={classNames('btn btn-outline-success btn-sm', {
                                                                    'btn-loading': pairingId === rep.id,
                                                                })}
                                                                onClick={() => handlePairMesh(rep.id, idx)}
                                                                disabled={pairingId === rep.id || syncing}>
                                                                {rep.peer_node_id
                                                                    ? t('sync_reconnect_mesh_btn', 'Reconnect Mesh')
                                                                    : t('sync_pair_mesh_btn', 'Pair Mesh')}
                                                            </button>
                                                        )}
                                                        <button
                                                            type="button"
                                                            className={classNames('btn btn-outline-primary btn-sm', {
                                                                'btn-loading': isTesting,
                                                            })}
                                                            onClick={() => handleTestReplica(rep)}
                                                            disabled={isTesting}>
                                                            {t('test', 'Test')}
                                                        </button>
                                                        <button
                                                            type="button"
                                                            className="btn btn-outline-success btn-sm"
                                                            onClick={() => handleRunSync(rep.id)}
                                                            disabled={syncing}>
                                                            {t('sync_now_single', 'Sync')}
                                                        </button>
                                                        <button
                                                            type="button"
                                                            className="btn btn-outline-secondary btn-sm"
                                                            onClick={() => openEditReplica(idx)}>
                                                            {t('edit', 'Edit')}
                                                        </button>
                                                        <button
                                                            type="button"
                                                            className="btn btn-outline-danger btn-sm"
                                                            onClick={() => handleDeleteReplica(idx)}>
                                                            {t('delete', 'Delete')}
                                                        </button>
                                                    </div>
                                                </div>
                                            );
                                        })}
                                    </div>
                                )}
                            </Card>
                        </div>

                        <div className="col-md-12">
                            <Card
                                title={t('sync_features_title', 'Synchronized Features')}
                                subtitle={t(
                                    'sync_features_subtitle',
                                    'Choose which configuration sections are pushed to replicas.',
                                )}
                                bodyType="card-body box-body--settings">
                                <div className="sync-feature-header-bar">
                                    <div className="sync-feature-section-title">
                                        {t('sync_standard_features', 'Standard AdGuard Home Sections')}
                                    </div>
                                    <div className="sync-actions-row">
                                        <button
                                            type="button"
                                            className="btn btn-outline-secondary btn-sm"
                                            onClick={() => setAllFeatures(true)}>
                                            {t('select_all', 'Select all')}
                                        </button>
                                        <button
                                            type="button"
                                            className="btn btn-outline-secondary btn-sm"
                                            onClick={() => setAllFeatures(false)}>
                                            {t('unselect_all', 'Clear all')}
                                        </button>
                                    </div>
                                </div>

                                <div className="sync-features-grid">
                                    {STANDARD_FEATURE_KEYS.map((key) => {
                                        const isOn = Boolean(config.features[key]);
                                        return (
                                            <div
                                                key={key}
                                                className={classNames('sync-feature-tile', {
                                                    'sync-feature-tile--active': isOn,
                                                })}>
                                                <Checkbox
                                                    name={`feat_${key}`}
                                                    title={featureLabel(key)}
                                                    value={isOn}
                                                    onChange={(val: boolean) =>
                                                        updateLocalConfig({
                                                            ...config,
                                                            features: { ...config.features, [key]: val },
                                                        })
                                                    }
                                                />
                                            </div>
                                        );
                                    })}
                                </div>

                                <div className="sync-feature-header-bar">
                                    <div className="sync-feature-section-title">
                                        {t('sync_fork_extensions', 'Extended Fork Sections')}
                                    </div>
                                </div>

                                <div className="sync-features-grid">
                                    {FORK_FEATURE_KEYS.map((key) => {
                                        const isOn = Boolean(config.features[key]);
                                        return (
                                            <div
                                                key={key}
                                                className={classNames('sync-feature-tile', {
                                                    'sync-feature-tile--active': isOn,
                                                })}>
                                                <Checkbox
                                                    name={`feat_${key}`}
                                                    title={featureLabel(key)}
                                                    value={isOn}
                                                    onChange={(val: boolean) =>
                                                        updateLocalConfig({
                                                            ...config,
                                                            features: { ...config.features, [key]: val },
                                                        })
                                                    }
                                                />
                                            </div>
                                        );
                                    })}
                                </div>

                                <div className="sync-footer-actions">
                                    <button
                                        type="button"
                                        className={classNames('btn btn-success btn-standard', { 'btn-loading': saving })}
                                        onClick={() => saveConfig(config)}
                                        disabled={saving}>
                                        {t('save_config', 'Save')}
                                    </button>
                                </div>
                            </Card>
                        </div>

                        {history.length > 0 && (
                            <div className="col-md-12">
                                <Card
                                    title={t('sync_history_title', 'Recent Sync History')}
                                    headerExtra={
                                        <button
                                            type="button"
                                            className={classNames('btn btn-outline-danger btn-sm', {
                                                'btn-loading': clearingHistory,
                                            })}
                                            onClick={handleClearAllHistory}
                                            disabled={clearingHistory}>
                                            {t('sync_clear_history', 'Clear all')}
                                        </button>
                                    }
                                    bodyType="card-body box-body--settings">
                                    <div className="sync-history-table-wrap">
                                        <table className="sync-history-table">
                                            <thead>
                                                <tr>
                                                    <th>{t('time_table_header', 'Time')}</th>
                                                    <th>{t('sync_replica_col', 'Replica')}</th>
                                                    <th>{t('sync_trigger_col', 'Trigger')}</th>
                                                    <th>{t('sync_mode_col', 'Mode')}</th>
                                                    <th>{t('sync_status_col', 'Status')}</th>
                                                    <th>{t('sync_duration_col', 'Duration')}</th>
                                                    <th />
                                                </tr>
                                            </thead>
                                            <tbody>
                                                {history.map((ev, idx) => (
                                                    <tr key={`${ev.timestamp}-${idx}`}>
                                                        <td>{formatIsoTime(ev.timestamp)}</td>
                                                        <td>{ev.replica_name || ev.replica_id}</td>
                                                        <td>{triggerLabel(ev.trigger)}</td>
                                                        <td>{ev.mode_used || '—'}</td>
                                                        <td>
                                                            <span className={stateBadgeClass(ev.state)}>
                                                                {stateLabel(ev.state)}
                                                            </span>
                                                            {ev.error && (
                                                                <div
                                                                    className="sync-replica-card__error"
                                                                    title={ev.error}>
                                                                    {formatSyncError(ev.error)}
                                                                </div>
                                                            )}
                                                        </td>
                                                        <td>{ev.duration_ms} ms</td>
                                                        <td>
                                                            <button
                                                                type="button"
                                                                className="sync-history-del-btn"
                                                                title={t('delete', 'Delete')}
                                                                aria-label={t('delete', 'Delete')}
                                                                onClick={() => handleDeleteHistoryItem(ev)}>
                                                                ×
                                                            </button>
                                                        </td>
                                                    </tr>
                                                ))}
                                            </tbody>
                                        </table>
                                    </div>
                                </Card>
                            </div>
                        )}
                    </div>
                </div>
            )}

            <ReactModal
                isOpen={modalOpen}
                closeTimeoutMS={0}
                onRequestClose={() => setModalOpen(false)}
                className="Modal__Bootstrap modal-dialog modal-dialog-centered">
                <div className="modal-content">
                    <div className="modal-header">
                        <h4 className="modal-title">
                            {editingIndex === null
                                ? t('sync_add_replica', 'Add replica')
                                : t('sync_edit_replica', 'Edit replica')}
                        </h4>
                        <button
                            type="button"
                            className="close"
                            onClick={() => setModalOpen(false)}
                            aria-label="Close">
                            <span className="sr-only">Close</span>
                        </button>
                    </div>
                    <form onSubmit={handleSaveDraftReplica}>
                        <div className="modal-body sync-modal-grid">
                            <div>
                                <label className="form__label">{t('sync_replica_name_label', 'Replica name')}</label>
                                <input
                                    type="text"
                                    className="form-control"
                                    placeholder="DNS Secondary"
                                    value={draftReplica.name}
                                    onChange={(e) => setDraftReplica({ ...draftReplica, name: e.target.value })}
                                />
                            </div>
                            <div>
                                <label className="form__label">URL</label>
                                <input
                                    type="url"
                                    required
                                    className="form-control"
                                    placeholder="http://192.168.1.3:3000"
                                    value={draftReplica.url}
                                    onChange={(e) => setDraftReplica({ ...draftReplica, url: e.target.value })}
                                />
                            </div>
                            <div className="sync-modal-row">
                                <div>
                                    <label className="form__label">{t('username_label', 'Username')}</label>
                                    <input
                                        type="text"
                                        className="form-control"
                                        value={draftReplica.username}
                                        onChange={(e) =>
                                            setDraftReplica({ ...draftReplica, username: e.target.value })
                                        }
                                    />
                                </div>
                                <div>
                                    <label className="form__label">{t('password_label', 'Password')}</label>
                                    <input
                                        type="password"
                                        className="form-control"
                                        placeholder={draftReplica.has_password ? '••••••••' : ''}
                                        value={draftReplica.password || ''}
                                        onChange={(e) =>
                                            setDraftReplica({ ...draftReplica, password: e.target.value })
                                        }
                                    />
                                </div>
                            </div>
                            <div>
                                <label className="form__label">{t('sync_mode_col', 'Sync Mode')}</label>
                                <CustomDropdownSelect<'auto' | 'fork' | 'standard'>
                                    id="sync-replica-mode"
                                    value={draftReplica.sync_mode}
                                    options={[
                                        { value: 'auto', label: t('sync_mode_auto', 'Auto (Fork snapshot + Standard fallback)') },
                                        { value: 'fork', label: t('sync_mode_fork', 'Fork Snapshot (/control/settings/import)') },
                                        { value: 'standard', label: t('sync_mode_standard', 'Standard AdGuard Home REST API') },
                                    ]}
                                    onChange={(val) => setDraftReplica({ ...draftReplica, sync_mode: val })}
                                />
                            </div>
                            <div className="sync-feature-tile">
                                <Checkbox
                                    name="rep_enabled"
                                    title={t('enabled', 'Enabled')}
                                    value={draftReplica.enabled}
                                    onChange={(val: boolean) => setDraftReplica({ ...draftReplica, enabled: val })}
                                />
                            </div>
                            <div className="sync-feature-tile">
                                <Checkbox
                                    name="rep_bidirectional"
                                    title={t('sync_bidirectional_toggle', 'Bidirectional Mesh (auto-pair reverse sync on peer)')}
                                    value={draftReplica.bidirectional}
                                    onChange={(val: boolean) =>
                                        setDraftReplica({ ...draftReplica, bidirectional: val })
                                    }
                                />
                            </div>
                            <div className="sync-feature-tile">
                                <Checkbox
                                    name="rep_insecure"
                                    title={t('sync_skip_tls_verify', 'Skip TLS certificate verification')}
                                    value={draftReplica.insecure_skip_verify}
                                    onChange={(val: boolean) =>
                                        setDraftReplica({ ...draftReplica, insecure_skip_verify: val })
                                    }
                                />
                            </div>
                            <div className="sync-feature-tile">
                                <Checkbox
                                    name="rep_autosetup"
                                    title={t('sync_auto_setup', 'Auto-initialize unconfigured replica (autoSetup)')}
                                    value={draftReplica.auto_setup}
                                    onChange={(val: boolean) => setDraftReplica({ ...draftReplica, auto_setup: val })}
                                />
                            </div>
                            {probeResult && (
                                <div
                                    className={classNames('sync-probe-banner', {
                                        'sync-probe-banner--warn': probeResult.reachable && probeResult.needs_install,
                                        'sync-probe-banner--error': !probeResult.reachable,
                                    })}>
                                    <span className="sync-probe-banner__icon" aria-hidden="true">
                                        {probeResult.reachable && !probeResult.needs_install ? (
                                            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round">
                                                <polyline points="20 6 9 17 4 12" />
                                            </svg>
                                        ) : probeResult.reachable ? (
                                            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round">
                                                <circle cx="12" cy="12" r="10" />
                                                <line x1="12" y1="8" x2="12" y2="12" />
                                                <line x1="12" y1="16" x2="12.01" y2="16" />
                                            </svg>
                                        ) : (
                                            <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round">
                                                <circle cx="12" cy="12" r="10" />
                                                <line x1="15" y1="9" x2="9" y2="15" />
                                                <line x1="9" y1="9" x2="15" y2="15" />
                                            </svg>
                                        )}
                                    </span>
                                    <div className="sync-probe-banner__body">
                                        <div className="sync-probe-banner__title">
                                            {!probeResult.reachable
                                                ? t('sync_probe_fail_title', 'Connection failed')
                                                : probeResult.needs_install
                                                ? t('sync_probe_needs_setup_title', 'Initial setup required')
                                                : t('sync_probe_ok_title', 'Connection verified')}
                                        </div>
                                        {probeResult.reachable ? (
                                            <div className="sync-probe-banner__chips">
                                                <span className="sync-badge sync-badge--neutral">
                                                    {probeResult.needs_install
                                                        ? t('sync_needs_setup', 'Needs setup')
                                                        : probeResult.version || 'AdGuard Home'}
                                                </span>
                                                <span
                                                    className={classNames(
                                                        'sync-badge',
                                                        probeResult.supports_fork_sync
                                                            ? 'sync-badge--success'
                                                            : 'sync-badge--unchanged',
                                                    )}>
                                                    {probeResult.supports_fork_sync
                                                        ? t('sync_probe_mode_fork', 'Mesh / Fork Snapshot')
                                                        : t('sync_probe_mode_standard', 'Standard REST')}
                                                </span>
                                                {typeof probeResult.protection_enabled === 'boolean' &&
                                                    !probeResult.needs_install && (
                                                        <span
                                                            className={classNames(
                                                                'sync-badge',
                                                                probeResult.protection_enabled
                                                                    ? 'sync-badge--success'
                                                                    : 'sync-badge--partial',
                                                            )}>
                                                            {probeResult.protection_enabled
                                                                ? t('sync_probe_dns_active', 'DNS protection active')
                                                                : t('sync_probe_dns_paused', 'DNS protection paused')}
                                                        </span>
                                                    )}
                                            </div>
                                        ) : (
                                            <div className="sync-probe-banner__error">
                                                {formatSyncError(probeResult.error)}
                                            </div>
                                        )}
                                    </div>
                                </div>
                            )}
                        </div>
                        <div className="modal-footer">
                            <div className="btn-list">
                                <button
                                    type="button"
                                    className={classNames('btn btn-outline-primary', {
                                        'btn-loading': testingId === (draftReplica.id || draftReplica.url),
                                    })}
                                    onClick={() => handleTestReplica(draftReplica, true)}
                                    disabled={testingId === (draftReplica.id || draftReplica.url)}>
                                    {t('test', 'Test')}
                                </button>
                                <button
                                    type="button"
                                    className="btn btn-secondary"
                                    onClick={() => setModalOpen(false)}>
                                    {t('cancel', 'Cancel')}
                                </button>
                                <button type="submit" className="btn btn-success">
                                    {t('save_btn', 'Save')}
                                </button>
                            </div>
                        </div>
                    </form>
                </div>
            </ReactModal>
        </>
    );
};

export default ClusterSync;
