import { handleActions } from 'redux-actions';

import { normalizeTopClients } from '../helpers/helpers';
import { DAY, HOUR, STATS_INTERVALS_DAYS, TIME_UNITS } from '../helpers/constants';

import * as actions from '../actions/stats';

const defaultStats = {
    dnsQueries: [],
    blockedFiltering: [],
    replacedParental: [],
    replacedSafebrowsing: [],
    topBlockedDomains: [],
    topClients: [],
    topQueriedDomains: [],
    numBlockedFiltering: 0,
    numDnsQueries: 0,
    numReplacedParental: 0,
    numReplacedSafebrowsing: 0,
    numReplacedSafesearch: 0,
    numEncryptedDns: 0,
    numDnssec: 0,
    avgProcessingTime: 0,
    timeUnits: TIME_UNITS.HOURS,
    viewInterval: null as number | null,
    topBlockedFilterLists: [],
    systemInfo: null,
    gafamStats: {},
    upstreamsInfo: {},
};

const normalizeSystemInfo = (system: any) => {
    if (!system) {
        return null;
    }

    return {
        os: system.os || '',
        osVersion: system.os_version || '',
        arch: system.arch || '',
        hostname: system.hostname || '',
        numCpu: system.num_cpu || 0,
        cpuModel: system.cpu_model || '',
        cpuUsage: system.cpu_usage || 0,
        memoryTotal: system.memory_total || 0,
        memoryUsed: system.memory_used || 0,
        memoryUsage: system.memory_usage || 0,
        memoryFree: system.memory_free || 0,
        diskPath: system.disk_path || '',
        diskTotal: system.disk_total || 0,
        diskUsed: system.disk_used || 0,
        diskUsage: system.disk_usage || 0,
        diskFree: system.disk_free || 0,
        uptimeSeconds: system.uptime_seconds || 0,
        localIps: Array.isArray(system.local_ips) ? system.local_ips : [],
        publicIp: system.public_ip || '',
        isContainer: system.is_container || false,
        hostOs: system.host_os || '',
        systemTime: system.system_time || '',
    };
};

const stats = handleActions(
    {
        [actions.getStatsConfigRequest.toString()]: (state: any) => ({
            ...state,
            processingGetConfig: true,
        }),
        [actions.getStatsConfigFailure.toString()]: (state: any) => ({
            ...state,
            processingGetConfig: false,
        }),
        [actions.getStatsConfigSuccess.toString()]: (state, { payload }: any) => ({
            ...state,
            ...payload,

            viewInterval:
                state.viewInterval && payload.interval && state.viewInterval <= payload.interval
                    ? state.viewInterval
                    : null,
            customInterval: !STATS_INTERVALS_DAYS.includes(payload.interval) ? payload.interval / HOUR : null,

            processingGetConfig: false,
        }),

        [actions.setStatsViewInterval.toString()]: (state: any, { payload }: any) => ({
            ...state,
            viewInterval: payload ?? null,
        }),

        [actions.setStatsConfigRequest.toString()]: (state: any) => ({
            ...state,
            processingSetConfig: true,
        }),
        [actions.setStatsConfigFailure.toString()]: (state: any) => ({
            ...state,
            processingSetConfig: false,
        }),
        [actions.setStatsConfigSuccess.toString()]: (state, { payload }: any) => ({
            ...state,
            ...payload,
            viewInterval:
                state.viewInterval && payload.interval && state.viewInterval <= payload.interval
                    ? state.viewInterval
                    : null,
            processingSetConfig: false,
        }),

        [actions.getStatsRequest.toString()]: (state: any) => ({
            ...state,
            processingStats: true,
        }),
        [actions.getStatsFailure.toString()]: (state: any) => ({
            ...state,
            processingStats: false,
        }),
        [actions.getStatsSuccess.toString()]: (state: any, { payload }: any) => {
            const {
                dns_queries: dnsQueries,
                blocked_filtering: blockedFiltering,
                replaced_parental: replacedParental,
                replaced_safebrowsing: replacedSafebrowsing,
                top_blocked_domains: topBlockedDomains,
                top_clients: topClients,
                top_queried_domains: topQueriedDomains,
                num_blocked_filtering: numBlockedFiltering,
                num_dns_queries: numDnsQueries,
                num_replaced_parental: numReplacedParental,
                num_replaced_safebrowsing: numReplacedSafebrowsing,
                num_replaced_safesearch: numReplacedSafesearch,
                num_encrypted_dns: numEncryptedDns,
                num_dnssec: numDnssec,
                avg_processing_time: avgProcessingTime,
                top_upstreams_responses: topUpstreamsResponses,
                top_upstrems_avg_time: topUpstreamsAvgTime,
                top_blocked_filter_lists: topBlockedFilterLists,
                time_units: timeUnits,
                system,
            } = payload;

            const newState = {
                ...state,
                processingStats: false,
                dnsQueries,
                blockedFiltering,
                replacedParental,
                replacedSafebrowsing,
                topBlockedDomains,
                topClients,
                normalizedTopClients: normalizeTopClients(topClients),
                topQueriedDomains,
                numBlockedFiltering,
                numDnsQueries,
                numReplacedParental,
                numReplacedSafebrowsing,
                numReplacedSafesearch,
                numEncryptedDns,
                numDnssec,
                avgProcessingTime,
                topUpstreamsResponses,
                topUpstreamsAvgTime,
                topBlockedFilterLists,
                timeUnits,
                systemInfo: normalizeSystemInfo(system),
                gafamStats: payload.gafam_stats || {},
            };

            return newState;
        },
        [actions.getUpstreamsInfoSuccess.toString()]: (state: any, { payload }: any) => ({
            ...state,
            upstreamsInfo: {
                ...(state.upstreamsInfo || {}),
                ...(payload || {}),
            },
        }),
        [actions.resetStatsRequest.toString()]: (state: any) => ({
            ...state,
            processingReset: true,
        }),
        [actions.resetStatsFailure.toString()]: (state: any) => ({
            ...state,
            processingReset: false,
        }),
        [actions.resetStatsSuccess.toString()]: (state: any) => ({
            ...state,
            ...defaultStats,
            processingReset: false,
        }),
    },
    {
        processingGetConfig: false,
        processingSetConfig: false,
        processingStats: true,
        processingReset: false,
        interval: DAY,
        customInterval: null,
        ...defaultStats,
    },
);

export default stats;
