import React, { Dispatch, memo, SetStateAction } from 'react';
import classNames from 'classnames';
import { useTranslation } from 'react-i18next';
import { shallowEqual, useDispatch, useSelector } from 'react-redux';

import {
    captitalizeWords,
    checkFiltered,
    getFilterNames,
    getRulesToFilterList,
    formatDateTime,
    formatElapsedMs,
    formatTime,
    getBlockingClientName,
    getServiceName,
    processContent,
} from '../../../helpers/helpers';
import {
    BLOCK_ACTIONS,
    DEFAULT_SHORT_DATE_FORMAT_OPTIONS,
    DEFAULT_TIME_FORMAT,
    FILTERED_STATUS,
    FILTERED_STATUS_TO_META_MAP,
    LONG_TIME_FORMAT,
    QUERY_STATUS_COLORS,
    SCHEME_TO_PROTOCOL_MAP,
} from '../../../helpers/constants';
import { getSourceData } from '../../../helpers/trackers/trackers';

import { toggleBlocking, toggleBlockingForClient } from '../../../actions';

import DateCell from './DateCell';

import DomainCell from './DomainCell';

import ResponseCell from './ResponseCell';

import ClientCell from './ClientCell';
import { toggleClientBlock } from '../../../actions/access';
import { getBlockClientInfo, BUTTON_PREFIX } from './helpers';
import { updateLogs } from '../../../actions/queryLogs';
import { confirmDialog } from '../../ui/ConfirmModal';
import { DeviceTypeIcon } from '../../Dashboard/MobileStatsList';
import { getClientDisplayName } from '../../../helpers/renderFormattedClientCell';

import '../Logs.css';
import { RootState } from '../../../initialState';

const SHORT_PROTOCOL_MAP: Record<string, string> = {
    plain: 'DNS',
    doh: 'DoH',
    dot: 'DoT',
    doq: 'DoQ',
    dnscrypt: 'DNSCrypt',
};

interface RowProps {
    style?: object;
    rowProps: {
        reason: string;
        answer_dnssec: boolean;
        client: string;
        domain: string;
        unicodeName?: string;
        elapsedMs: string;
        response: unknown[];
        time: string;
        tracker?: {
            name: string;
            category: string;
        };
        upstream: string;
        cached: boolean;
        type: string;
        client_proto: string;
        client_id?: string;
        ecs?: string;
        client_info?: {
            name: string;
            mac?: string;
            vendor?: string;
            model?: string;
            device_type?: string;
            source?: string;
            randomized_mac?: boolean;
            whois: {
                country?: string;
                country_code?: string;
                city?: string;
                orgname?: string;
            };
            disallowed: boolean;
            disallowed_rule: string;
        };
        rules?: {
            text: string;
            filter_list_id: number;
        }[];
        originalResponse?: unknown[];
        status: string;
        service_name?: string;
    };
    isSmallScreen: boolean;
    setDetailedDataCurrent: Dispatch<SetStateAction<any>>;
    setButtonType: (...args: unknown[]) => unknown;
    setModalOpened: (...args: unknown[]) => unknown;
}

const Row = memo(
    ({
        style,
        rowProps,
        rowProps: { reason },
        isSmallScreen,
        setDetailedDataCurrent,
        setButtonType,
        setModalOpened,
    }: RowProps) => {
        const dispatch = useDispatch();
        const { t } = useTranslation();

        const dnssec_enabled = useSelector((state: RootState) => state.dnsConfig.dnssec_enabled);

        const filters = useSelector((state: RootState) => state.filtering.filters, shallowEqual);

        const whitelistFilters = useSelector((state: RootState) => state.filtering.whitelistFilters, shallowEqual);

        const autoClients = useSelector((state: RootState) => state.dashboard.autoClients, shallowEqual);

        const processingSet = useSelector((state: RootState) => state.access.processingSet);

        const allowedClients = useSelector((state: RootState) => state.access.allowed_clients, shallowEqual);

        const services = useSelector((state: RootState) => state?.services);

        const clients = useSelector((state: RootState) => state.dashboard.clients);

        const onClick = () => {
            if (!isSmallScreen) {
                return;
            }
            const {
                answer_dnssec,
                client,
                domain,
                elapsedMs,
                client_info,
                response,
                time,
                tracker,
                upstream,
                type,
                client_proto,
                client_id,
                rules,
                originalResponse,
                status,
                service_name,
                cached,
            } = rowProps;

            const hasTracker = !!tracker;

            const autoClient = autoClients.find((ac: any) => ac.ip === client);

            const source = client_info?.source || autoClient?.source;
            const vendor = client_info?.vendor || autoClient?.vendor;
            const model = client_info?.model || autoClient?.model;
            const mac = client_info?.mac || autoClient?.mac;
            const deviceType = client_info?.device_type || autoClient?.device_type;
            const randomizedMac = Boolean(client_info?.randomized_mac ?? autoClient?.randomized_mac);
            const resolvedName = client_info?.name || autoClient?.name || client_id;

            const formattedElapsedMs = formatElapsedMs(elapsedMs, t);
            const isFiltered = checkFiltered(reason);

            const isBlocked =
                reason === FILTERED_STATUS.FILTERED_BLACK_LIST || reason === FILTERED_STATUS.FILTERED_BLOCKED_SERVICE;

            const buttonType = isFiltered ? BLOCK_ACTIONS.UNBLOCK : BLOCK_ACTIONS.BLOCK;
            const onToggleBlock = async () => {
                await dispatch(toggleBlocking(buttonType, domain));
                await dispatch(updateLogs());
                setModalOpened(false);
            };

            const isBlockedByResponse = Boolean(originalResponse?.length) && isBlocked;
            const requestStatus = t(
                isBlockedByResponse ? 'blocked_by_cname_or_ip' : FILTERED_STATUS_TO_META_MAP[reason]?.LABEL || reason,
            );

            const protocol = t(SCHEME_TO_PROTOCOL_MAP[client_proto]) || '';

            const sourceData = getSourceData(tracker);

            const {
                confirmMessage,
                buttonKey: blockingClientKey,
                lastRuleInAllowlist,
            } = getBlockClientInfo(
                client,
                client_info?.disallowed || false,
                client_info?.disallowed_rule || '',
                allowedClients,
            );

            const blockingForClientKey = isFiltered ? 'unblock_for_this_client_only' : 'block_for_this_client_only';
            const clientNameBlockingFor = getBlockingClientName(clients, client);

            const onBlockingForClientClick = async () => {
                await dispatch(toggleBlockingForClient(buttonType, domain, clientNameBlockingFor));
                await dispatch(updateLogs());
                setModalOpened(false);
            };

            const onBlockingClientClick = async () => {
                const isDisallowed = Boolean(client_info?.disallowed);
                const confirmed = await confirmDialog({
                    title: t(isDisallowed ? 'unblock_client' : 'block_client'),
                    message: confirmMessage,
                    confirmText: t(isDisallowed ? 'unblock_client' : 'block_client'),
                    variant: isDisallowed ? 'success' : 'danger',
                });
                if (confirmed) {
                    await dispatch(
                        toggleClientBlock(client, client_info?.disallowed || false, client_info?.disallowed_rule || ''),
                    );
                    await dispatch(updateLogs());
                    setModalOpened(false);
                }
            };

            const blockButton = (
                <>
                    <div className="title--border" />

                    <button
                        type="button"
                        className={classNames(
                            'button-action--arrow-option mb-1',
                            { 'bg--danger': !isFiltered },
                            { 'bg--green': isFiltered },
                        )}
                        onClick={onToggleBlock}>
                        {t(buttonType)}
                    </button>
                </>
            );

            const blockForClientButton = (
                <button
                    className="text-center font-weight-bold py-1 button-action--arrow-option"
                    onClick={onBlockingForClientClick}>
                    {t(blockingForClientKey)}
                </button>
            );

            const blockClientButton = (
                <button
                    className="text-center font-weight-bold py-1 button-action--arrow-option"
                    onClick={onBlockingClientClick}
                    disabled={processingSet || lastRuleInAllowlist}>
                    {t(blockingClientKey)}
                </button>
            );

            const detailedData = {
                time_table_header: formatTime(time, LONG_TIME_FORMAT),

                date: formatDateTime(time, DEFAULT_SHORT_DATE_FORMAT_OPTIONS),
                encryption_status: isBlocked ? <div className="bg--danger">{requestStatus}</div> : requestStatus,
                ...(FILTERED_STATUS.FILTERED_BLOCKED_SERVICE &&
                    service_name &&
                    services.allServices && { service_name: getServiceName(services.allServices, service_name) }),
                domain,
                type_table_header: type,
                protocol,
                known_tracker: hasTracker && 'title',
                table_name: tracker?.name,
                category_label: hasTracker && captitalizeWords(tracker.category),
                tracker_source: hasTracker && sourceData && (
                    <a href={sourceData.url} target="_blank" rel="noopener noreferrer" className="link--green">
                        {sourceData.name}
                    </a>
                ),
                response_details: 'title',
                install_settings_dns: upstream,
                ...(cached && {
                    served_from_cache_label: (
                        <svg className="icons icon--20 icon--green">
                            <use xlinkHref="#check" />
                        </svg>
                    ),
                }),
                elapsed: formattedElapsedMs,
                ...(rules?.length > 0 && { rule_label: getRulesToFilterList(rules, filters, whitelistFilters) }),
                response_table_header: response?.join('\n'),
                response_code: status,
                client_details: 'title',
                ip_address: client,
                name: resolvedName,
                vendor_label: vendor,
                device_model_label: model,
                device_type_label: deviceType ? t(`device_type_${deviceType}`, deviceType) : undefined,
                mac_address_label: mac ? (randomizedMac ? `${mac} (${t('private_mac_label')})` : mac) : undefined,
                country: client_info?.whois?.country,
                city: client_info?.whois?.city,
                network: client_info?.whois?.orgname,
                source_label: source,
                validated_with_dnssec: dnssec_enabled ? Boolean(answer_dnssec) : false,
                original_response: originalResponse?.join('\n'),
                [BUTTON_PREFIX + buttonType]: blockButton,
                [BUTTON_PREFIX + blockingForClientKey]: blockForClientButton,
                [BUTTON_PREFIX + blockingClientKey]: blockClientButton,
            };

            setDetailedDataCurrent(processContent(detailedData));
            setButtonType(buttonType);
            setModalOpened(true);
        };

        const isDetailed = useSelector((state: RootState) => state.queryLogs.isDetailed);

        const statusMeta = FILTERED_STATUS_TO_META_MAP?.[reason];
        const statusColor = statusMeta?.COLOR ?? QUERY_STATUS_COLORS.WHITE;
        const isBlocked =
            reason === FILTERED_STATUS.FILTERED_BLACK_LIST || reason === FILTERED_STATUS.FILTERED_BLOCKED_SERVICE;
        const isBlockedByResponse = Boolean(rowProps.originalResponse?.length) && isBlocked;
        const statusLabel = t(
            isBlockedByResponse ? 'blocked_by_cname_or_ip' : statusMeta?.LABEL || reason,
        );
        const displayDomain = rowProps.unicodeName || rowProps.domain;
        const formattedTime = rowProps.time ? formatTime(rowProps.time, DEFAULT_TIME_FORMAT) : '–';
        const formattedElapsed = formatElapsedMs(rowProps.elapsedMs, t);
        const protocolLabel =
            SHORT_PROTOCOL_MAP[rowProps.client_proto] || t(SCHEME_TO_PROTOCOL_MAP[rowProps.client_proto]) || '';

        const mobileAutoClient = autoClients.find((ac: any) => ac.ip === rowProps.client);
        const mergedClientInfo = {
            ...(rowProps.client_info || {}),
            name: rowProps.client_info?.name || mobileAutoClient?.name || rowProps.client_id || '',
            vendor: rowProps.client_info?.vendor || mobileAutoClient?.vendor,
            model: rowProps.client_info?.model || mobileAutoClient?.model,
            device_type: rowProps.client_info?.device_type || mobileAutoClient?.device_type,
            randomized_mac: rowProps.client_info?.randomized_mac ?? mobileAutoClient?.randomized_mac,
        };
        const clientPrimary = getClientDisplayName(mergedClientInfo) || rowProps.client_id || rowProps.client;
        const clientVendorHint =
            mergedClientInfo.vendor &&
            clientPrimary.toLowerCase().indexOf(mergedClientInfo.vendor.toLowerCase()) === -1
                ? mergedClientInfo.vendor
                : '';
        const clientDisplay =
            clientPrimary !== rowProps.client
                ? `${clientPrimary} (${clientVendorHint ? `${clientVendorHint} · ` : ''}${rowProps.client})`
                : rowProps.client;
        const countryCode = rowProps.client_info?.whois?.country_code;

        let ruleOrElapsed = formattedElapsed;
        if (reason === FILTERED_STATUS.FILTERED_BLOCKED_SERVICE && rowProps.service_name && services.allServices) {
            ruleOrElapsed = getServiceName(services.allServices, rowProps.service_name);
        } else if (
            (reason === FILTERED_STATUS.FILTERED_BLACK_LIST || reason === FILTERED_STATUS.NOT_FILTERED_WHITE_LIST) &&
            rowProps.rules?.length > 0
        ) {
            ruleOrElapsed = getFilterNames(rowProps.rules, filters, whitelistFilters).join(', ');
        }

        const className = classNames(
            'logs__row',
            `logs__row--${statusColor}`,
            {
                'logs__cell--detailed': isDetailed,
            },
        );

        return (
            <div style={style} className={className} onClick={onClick} role="row" data-testid="querylog_cell">
                <DateCell {...rowProps} />

                <DomainCell {...rowProps} />

                <ResponseCell {...rowProps} />

                <ClientCell {...rowProps} />

                <div className="logs-mobile-card">
                    <div className="logs-mobile-card__top">
                        <div className="logs-mobile-card__domain-wrap">
                            {dnssec_enabled && rowProps.answer_dnssec && (
                                <svg className="icons icon--15 icon--green logs-mobile-card__icon" aria-hidden="true">
                                    <use xlinkHref="#lock" />
                                </svg>
                            )}
                            {rowProps.tracker && (
                                <svg className="icons icon--15 icon--green logs-mobile-card__icon" aria-hidden="true">
                                    <use xlinkHref="#privacy" />
                                </svg>
                            )}
                            <span className="logs-mobile-card__domain" title={displayDomain}>
                                {displayDomain}
                            </span>
                        </div>
                        <span className={classNames('logs-status-pill', `logs-status-pill--${statusColor}`)}>
                            {statusLabel}
                        </span>
                    </div>

                    <div className="logs-mobile-card__middle">
                        <div className="logs-mobile-card__client" title={clientDisplay}>
                            {countryCode && <span className="geo-cc-pill">{countryCode}</span>}
                            <DeviceTypeIcon deviceType={mergedClientInfo.device_type} />
                            <span className="logs-mobile-card__client-text">{clientDisplay}</span>
                        </div>

                        <div className="logs-mobile-card__time-wrap">
                            <span className="logs__time">{formattedTime}</span>
                            <span className="logs-mobile-card__chevron" aria-hidden="true">›</span>
                        </div>
                    </div>

                    {(rowProps.type || protocolLabel || rowProps.cached || ruleOrElapsed) && (
                        <div className="logs-mobile-card__chips">
                            {rowProps.type && <span className="logs-mobile-card__chip">{rowProps.type}</span>}
                            {protocolLabel && <span className="logs-mobile-card__chip">{protocolLabel}</span>}
                            {rowProps.cached && (
                                <span className="logs-mobile-card__chip logs-mobile-card__chip--cache">Cache</span>
                            )}
                            {ruleOrElapsed && (
                                <span className="logs-mobile-card__meta-detail" title={ruleOrElapsed}>
                                    {ruleOrElapsed}
                                </span>
                            )}
                        </div>
                    )}
                </div>
            </div>
        );
    },
);

Row.displayName = 'Row';

export default Row;
