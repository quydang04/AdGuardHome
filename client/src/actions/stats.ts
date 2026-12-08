import { createAction } from 'redux-actions';

import apiClient from '../api/Api';
import { normalizeTopStats, secondsToMilliseconds, getParamsForClientsSearch, addClientInfo } from '../helpers/helpers';
import { addErrorToast, addSuccessToast } from './toasts';

export const getStatsConfigRequest = createAction('GET_STATS_CONFIG_REQUEST');
export const getStatsConfigFailure = createAction('GET_STATS_CONFIG_FAILURE');
export const getStatsConfigSuccess = createAction('GET_STATS_CONFIG_SUCCESS');

export const getStatsConfig = () => async (dispatch: any) => {
    dispatch(getStatsConfigRequest());
    try {
        const data = await apiClient.getStatsConfig();
        dispatch(getStatsConfigSuccess(data));
    } catch (error) {
        dispatch(addErrorToast({ error }));
        dispatch(getStatsConfigFailure());
    }
};

export const setStatsConfigRequest = createAction('SET_STATS_CONFIG_REQUEST');
export const setStatsConfigFailure = createAction('SET_STATS_CONFIG_FAILURE');
export const setStatsConfigSuccess = createAction('SET_STATS_CONFIG_SUCCESS');

export const setStatsConfig = (config: any) => async (dispatch: any) => {
    dispatch(setStatsConfigRequest());
    try {
        await apiClient.setStatsConfig(config);
        dispatch(addSuccessToast('config_successfully_saved'));
        dispatch(setStatsConfigSuccess(config));
    } catch (error) {
        dispatch(addErrorToast({ error }));
        dispatch(setStatsConfigFailure());
    }
};

export const setStatsViewInterval = createAction('SET_STATS_VIEW_INTERVAL');

export const getStatsRequest = createAction('GET_STATS_REQUEST');
export const getStatsFailure = createAction('GET_STATS_FAILURE');
export const getStatsSuccess = createAction('GET_STATS_SUCCESS');
export const getUpstreamsInfoSuccess = createAction('GET_UPSTREAMS_INFO_SUCCESS');

export const getStats = (recentOverride?: number | null) => async (dispatch: any, getState?: any) => {
    dispatch(getStatsRequest());
    try {
        const stateStats = typeof getState === 'function' ? getState()?.stats : undefined;
        const recent = recentOverride !== undefined ? recentOverride : stateStats?.viewInterval;
        const maxInterval = stateStats?.interval;
        const validRecent = recent && maxInterval && recent <= maxInterval ? recent : null;
        const stats = await apiClient.getStats(validRecent);
        const normalizedTopClients = normalizeTopStats(stats.top_clients);

        const clientsParams = getParamsForClientsSearch(normalizedTopClients, 'name');
        const clients = await apiClient.searchClients(clientsParams);
        const topClientsWithInfo = addClientInfo(normalizedTopClients, clients, 'name');

        const topUpstreamsResponses = normalizeTopStats(stats.top_upstreams_responses);
        const topUpstreamsAvgTime = normalizeTopStats(stats.top_upstreams_avg_time);

        const normalizedStats = {
            ...stats,
            top_blocked_domains: normalizeTopStats(stats.top_blocked_domains),
            top_clients: topClientsWithInfo,
            top_queried_domains: normalizeTopStats(stats.top_queried_domains),
            avg_processing_time: secondsToMilliseconds(stats.avg_processing_time),
            top_upstreams_responses: topUpstreamsResponses,
            top_upstrems_avg_time: topUpstreamsAvgTime,
            top_blocked_filter_lists: normalizeTopStats(stats.top_blocked_filter_lists),
        };

        dispatch(getStatsSuccess(normalizedStats));

        const upstreamSet = new Set<string>();
        [...topUpstreamsResponses, ...topUpstreamsAvgTime].forEach((item: any) => {
            if (item?.name) {
                upstreamSet.add(item.name);
            }
        });
        if (upstreamSet.size > 0) {
            apiClient
                .getUpstreamsInfo(Array.from(upstreamSet))
                .then((res: any) => {
                    if (res?.upstreams) {
                        dispatch(getUpstreamsInfoSuccess(res.upstreams));
                    }
                })
                .catch(() => {});
        }
    } catch (error) {
        dispatch(addErrorToast({ error }));
        dispatch(getStatsFailure());
    }
};

export const resetStatsRequest = createAction('RESET_STATS_REQUEST');
export const resetStatsFailure = createAction('RESET_STATS_FAILURE');
export const resetStatsSuccess = createAction('RESET_STATS_SUCCESS');

export const resetStats = () => async (dispatch: any) => {
    dispatch(resetStatsRequest());
    try {
        await apiClient.resetStats();
        dispatch(addSuccessToast('statistics_cleared'));
        dispatch(resetStatsSuccess());
    } catch (error) {
        dispatch(addErrorToast({ error }));
        dispatch(resetStatsFailure());
    }
};
