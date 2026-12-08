import React, { useCallback, useEffect, useState } from 'react';
import { HashLink as Link } from 'react-router-hash-link';
import { useTranslation } from 'react-i18next';
import classNames from 'classnames';

import Card from '../ui/Card';
import apiClient from '../../api/Api';
import { SETTINGS_URLS } from '../../helpers/constants';

interface ClusterSyncStatsProps {
    subtitle: string;
    refreshButton: React.ReactNode;
}

interface SyncDashPeer {
    id: string;
    name: string;
    url: string;
    direction: 'mesh' | 'outbound' | 'inbound';
    state: string;
    durationMs?: number;
    time?: string;
}

const formatShortTime = (iso?: string) => {
    if (!iso) {
        return '—';
    }
    try {
        return new Date(iso).toLocaleString();
    } catch {
        return iso;
    }
};

const ClusterSyncStats = ({ subtitle, refreshButton }: ClusterSyncStatsProps) => {
    const { t } = useTranslation();
    const [loading, setLoading] = useState(true);
    const [syncing, setSyncing] = useState(false);
    const [data, setData] = useState<any>(null);

    const fetchStatus = useCallback(async () => {
        try {
            const res = await apiClient.getSyncStatus();
            setData(res);
        } catch {
            // Keep silent on dashboard background poll; dedicated page handles detailed errors.
        } finally {
            setLoading(false);
        }
    }, []);

    useEffect(() => {
        fetchStatus();
        const onUpdated = () => {
            fetchStatus();
        };
        window.addEventListener('agh:sync-updated', onUpdated);
        return () => {
            window.removeEventListener('agh:sync-updated', onUpdated);
        };
    }, [fetchStatus]);

    const handleQuickSync = async () => {
        setSyncing(true);
        try {
            const res = await apiClient.runSync();
            if (res) {
                setData((prev: any) => ({ ...prev, ...res }));
            }
        } catch {
            // Non-blocking quick sync trigger.
        } finally {
            setSyncing(false);
        }
    };

    const cfg = data?.config || {};
    const status = data?.status || {};
    const history: any[] = Array.isArray(data?.history) ? data.history : [];
    const replicas: any[] = Array.isArray(cfg.replicas) ? cfg.replicas : [];
    const inboundPeers: any[] = Object.values(status.inbound_peers || {});
    const replicaStates: Record<string, any> = status.replica_states || {};

    const outboundUrls = new Set(replicas.map((r) => (r.url || '').replace(/\/+$/, '').toLowerCase()));
    const extraInbounds = inboundPeers.filter(
        (p) => !p.url || !outboundUrls.has(String(p.url).replace(/\/+$/, '').toLowerCase()),
    );

    const peers: SyncDashPeer[] = [
        ...replicas.map((rep) => {
            const st = replicaStates[rep.id];
            const inb = inboundPeers.find(
                (p) =>
                    (rep.peer_node_id && p.node_id === rep.peer_node_id) ||
                    (p.url && String(p.url).replace(/\/+$/, '').toLowerCase() === String(rep.url || '').replace(/\/+$/, '').toLowerCase()),
            );
            const isMesh = Boolean(rep.bidirectional && (rep.has_mesh_token || inb?.direction === 'mesh'));
            return {
                id: rep.id || rep.url,
                name: rep.name || rep.url,
                url: rep.url || '',
                direction: isMesh ? ('mesh' as const) : ('outbound' as const),
                state: st?.state || (rep.enabled ? 'unchanged' : 'disabled'),
                durationMs: st?.duration_ms,
                time: st?.last_sync_at || inb?.last_seen_at,
            };
        }),
        ...extraInbounds.map((p, i) => ({
            id: p.node_id || p.url || `in-${i}`,
            name: p.name || p.url || p.node_id,
            url: p.url || '',
            direction: p.direction === 'mesh' ? ('mesh' as const) : ('inbound' as const),
            state: p.state || 'success',
            durationMs: p.duration_ms,
            time: p.last_seen_at,
        })),
    ];

    const totalNodes = 1 + peers.length;
    const okRuns = history.filter((h) => h.state === 'success' || h.state === 'unchanged').length;
    const errRuns = history.filter((h) => h.state === 'error').length;
    const timed = history.filter((h) => typeof h.duration_ms === 'number' && h.duration_ms > 0);
    const avgLatency = timed.length
        ? Math.round(timed.reduce((sum, h) => sum + h.duration_ms, 0) / timed.length)
        : 0;

    const stateLabel = (st: string) => {
        switch (st) {
            case 'success':
                return t('sync_state_success', 'Success');
            case 'unchanged':
                return t('sync_state_unchanged', 'Unchanged');
            case 'partial':
                return t('sync_state_partial', 'Partial');
            case 'error':
                return t('sync_state_error', 'Error');
            case 'disabled':
                return t('disabled', 'Disabled');
            default:
                return st;
        }
    };

    const dirLabel = (dir: SyncDashPeer['direction']) => {
        switch (dir) {
            case 'mesh':
                return t('sync_dir_mesh', '⇄ 2-Way Mesh');
            case 'inbound':
                return t('sync_dir_inbound', '← Inbound');
            default:
                return t('sync_dir_outbound', '→ Outbound');
        }
    };

    const headerExtra = (
        <div className="dash-sync__header-extra">
            <span className={classNames('dash-sync__pill', cfg.enabled ? 'dash-sync__pill--on' : 'dash-sync__pill--off')}>
                {cfg.enabled ? t('enabled', 'Enabled') : t('disabled', 'Disabled')}
            </span>
            <Link to={SETTINGS_URLS.sync} className="dash-sync__settings-link">
                {t('sync_dash_open_settings', 'Configure')}
            </Link>
        </div>
    );

    return (
        <Card
            title={t('sync_dash_title', 'Cluster Sync Statistics')}
            subtitle={subtitle}
            refresh={refreshButton}
            headerExtra={headerExtra}>
            {loading ? (
                <div className="text-muted small py-3">{t('loading_table_status', 'Loading…')}</div>
            ) : (
                <div className="dash-sync">
                    <div className="dash-sync__metrics">
                        <div className="dash-sync__metric">
                            <span className="dash-sync__metric-label">{t('sync_dash_nodes', 'Cluster nodes')}</span>
                            <span className="dash-sync__metric-val">{totalNodes}</span>
                        </div>
                        <div className="dash-sync__metric">
                            <span className="dash-sync__metric-label">{t('sync_dash_runs', 'Recent runs')}</span>
                            <span className="dash-sync__metric-val">
                                {okRuns}/{history.length}
                                {errRuns > 0 && <span className="dash-sync__err-tag"> ({errRuns})</span>}
                            </span>
                        </div>
                        <div className="dash-sync__metric">
                            <span className="dash-sync__metric-label">{t('sync_dash_avg_latency', 'Avg latency')}</span>
                            <span className="dash-sync__metric-val">{avgLatency > 0 ? `${avgLatency} ms` : '—'}</span>
                        </div>
                        <div className="dash-sync__metric">
                            <span className="dash-sync__metric-label">{t('sync_last_run', 'Last run')}</span>
                            <span className="dash-sync__metric-val dash-sync__metric-val--sm">
                                {formatShortTime(status.last_run_at)}
                            </span>
                        </div>
                    </div>

                    {peers.length === 0 ? (
                        <div className="dash-sync__empty">
                            <span>{t('sync_dash_no_peers', 'No sync peers configured yet.')}</span>
                            <Link to={SETTINGS_URLS.sync} className="btn btn-outline-success btn-sm">
                                {t('sync_add_replica', 'Add replica')}
                            </Link>
                        </div>
                    ) : (
                        <div className="dash-sync__peers">
                            {peers.slice(0, 4).map((peer) => (
                                <div key={peer.id} className="dash-sync__peer">
                                    <div className="dash-sync__peer-main">
                                        <span
                                            className={classNames('dash-sync__dot', {
                                                'dash-sync__dot--ok': peer.state === 'success' || peer.state === 'unchanged',
                                                'dash-sync__dot--err': peer.state === 'error',
                                                'dash-sync__dot--warn': peer.state === 'partial',
                                            })}
                                        />
                                        <span className="dash-sync__peer-name" title={peer.url || peer.name}>
                                            {peer.name}
                                        </span>
                                        <span className="dash-sync__dir-badge">{dirLabel(peer.direction)}</span>
                                    </div>
                                    <div className="dash-sync__peer-meta">
                                        {typeof peer.durationMs === 'number' && (
                                            <span className="dash-sync__latency">{peer.durationMs} ms</span>
                                        )}
                                        <span
                                            className={classNames('dash-sync__state', {
                                                'dash-sync__state--ok': peer.state === 'success',
                                                'dash-sync__state--unchanged': peer.state === 'unchanged',
                                                'dash-sync__state--err': peer.state === 'error',
                                                'dash-sync__state--warn': peer.state === 'partial',
                                            })}>
                                            {stateLabel(peer.state)}
                                        </span>
                                    </div>
                                </div>
                            ))}
                        </div>
                    )}

                    {replicas.length > 0 && (
                        <div className="dash-sync__footer">
                            <span className="dash-sync__next-run">
                                {t('sync_next_run', 'Next run')}: {formatShortTime(status.next_run_at)}
                            </span>
                            <button
                                type="button"
                                className={classNames('btn btn-outline-success btn-sm', { 'btn-loading': syncing })}
                                onClick={handleQuickSync}
                                disabled={syncing || status.running}>
                                {t('sync_run_now', 'Sync All Now')}
                            </button>
                        </div>
                    )}
                </div>
            )}
        </Card>
    );
};

export default ClusterSyncStats;
