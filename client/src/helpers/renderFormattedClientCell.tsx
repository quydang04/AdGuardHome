import React from 'react';

import { Link } from 'react-router-dom';

import { normalizeWhois } from './helpers';
import { DeviceTypeIcon } from '../components/Dashboard/MobileStatsList';
import CountryFlag from '../components/ui/CountryFlag';

export const getFormattedWhois = (whois: any) => {
    if (!whois || typeof whois !== 'object' || Object.keys(whois).length === 0) {
        return null;
    }

    const ispLabel = String(whois.isp || whois.orgname || '').trim();
    const asnLabel = String(whois.asn || '').trim();
    const city = String(whois.city || '').trim();
    const country = String(whois.country || '').trim();
    const region = String(whois.region || '').trim();
    const cc = String(whois.country_code || '').trim().toUpperCase();

    let locationLabel = [city, country || region].filter(Boolean).join(', ');
    if (!locationLabel) {
        const legacy = normalizeWhois(whois);
        locationLabel = String(legacy?.location || cc || '').trim();
    }
    let resolvedIsp = ispLabel;
    if (!resolvedIsp) {
        const legacy = normalizeWhois(whois);
        resolvedIsp = String(legacy?.orgname || '').trim();
    }

    if (!resolvedIsp && !locationLabel && !cc) {
        return null;
    }

    const fullLoc = [city, region && region !== city ? region : '', country || cc].filter(Boolean).join(', ');
    const fullNet = resolvedIsp && asnLabel ? `${resolvedIsp} (${asnLabel})` : resolvedIsp || asnLabel;
    const fullTooltip = [fullNet, fullLoc].filter(Boolean).join(' · ');

    return (
        <span className="whois-inline" title={fullTooltip}>
            {resolvedIsp && (
                <span className="whois-inline__item">
                    <svg
                        className="whois-inline__icon"
                        viewBox="0 0 24 24"
                        width="13"
                        height="13"
                        fill="none"
                        stroke="currentColor"
                        strokeWidth="2"
                        strokeLinecap="round"
                        strokeLinejoin="round"
                        aria-hidden="true">
                        <path d="M5 12.55a11 11 0 0 1 14.08 0" />
                        <path d="M1.42 9a16 16 0 0 1 21.16 0" />
                        <path d="M8.53 16.11a6 6 0 0 1 6.95 0" />
                        <line x1="12" y1="20" x2="12.01" y2="20" />
                    </svg>
                    <span>{resolvedIsp}</span>
                </span>
            )}
            {(cc || locationLabel) && (
                <span className="whois-inline__item">
                    {cc && <CountryFlag code={cc} />}
                    {locationLabel && <span>{locationLabel}</span>}
                </span>
            )}
        </span>
    );
};

/**
 * @param {string} value
 * @param {object} info
 * @param {string} info.name
 * @param {object} info.whois_info
 * @param {boolean} [isDetailed]
 * @param {boolean} [isLogs]
 * @returns {JSXElement}
 */
const isPrivateOrLocalIP = (ip: string): boolean =>
    ip === '127.0.0.1' ||
    ip === '::1' ||
    ip.startsWith('10.') ||
    ip.startsWith('192.168.') ||
    /^172\.(1[6-9]|2\d|3[01])\./.test(ip) ||
    ip.startsWith('fc') ||
    ip.startsWith('fd') ||
    ip.startsWith('fe80:');

export const getClientDisplayName = (info: any): string => {
    if (!info || typeof info !== 'object') {
        return '';
    }

    const name = String(info.name || '').trim();
    if (name) {
        return name;
    }

    const vendor = String(info.vendor || '').trim();
    const model = String(info.model || '').trim();
    if (vendor && model) {
        return model.toLowerCase().startsWith(vendor.toLowerCase()) ? model : `${vendor} ${model}`;
    }
    if (model) {
        return model;
    }
    if (vendor) {
        return vendor;
    }

    return info.randomized_mac ? 'Private MAC' : '';
};

export const getDeviceMetaBadge = (value: string, info: any) => {
    const displayName = getClientDisplayName(info);
    const hasCustomName = Boolean(String(info?.name || '').trim());
    const vendor = String(info?.vendor || '').trim();
    const model = String(info?.model || '').trim();
    const macLabel = String(info?.mac || '').trim();
    const sourceLabel = info?.source && info.source !== 'persistent' ? String(info.source).trim() : '';

    const showVendor =
        vendor && (hasCustomName || !displayName || !displayName.toLowerCase().includes(vendor.toLowerCase()))
            ? vendor
            : '';
    const showModel =
        model && (!displayName || !displayName.toLowerCase().includes(model.toLowerCase()))
            ? model
            : '';
    const privateMacLabel = !vendor && info?.randomized_mac && displayName !== 'Private MAC' ? 'Private MAC' : '';
    const primaryLabel = [showVendor, showModel, privateMacLabel].filter(Boolean).join(' · ');

    const netTag =
        value === '127.0.0.1' || value === '::1'
            ? 'Localhost'
            : isPrivateOrLocalIP(String(value))
              ? 'LAN'
              : '';

    const titleParts = [netTag, primaryLabel, macLabel, sourceLabel].filter(Boolean);
    if (titleParts.length === 0) {
        return null;
    }

    const hasPrimaryOrMac = Boolean(primaryLabel || macLabel);

    return (
        <span className="client-device-meta" title={titleParts.join(' · ')}>
            {netTag && <span className="client-net-pill">{netTag}</span>}
            {hasPrimaryOrMac || sourceLabel ? (
                <span className="client-device-meta__text">
                    {primaryLabel}
                    {macLabel && (primaryLabel ? <span className="client-device-mac"> ({macLabel})</span> : macLabel)}
                    {sourceLabel && (
                        <span className="client-device-source">
                            {hasPrimaryOrMac ? ` · ${sourceLabel}` : sourceLabel}
                        </span>
                    )}
                </span>
            ) : null}
        </span>
    );
};

export const renderFormattedClientCell = (value: any, info: any, isDetailed = false, _isLogs = false) => {
    let whoisContainer = null;
    let nameContainer = value;
    let deviceMeta = null;
    const showDeviceIcon = isDetailed;

    if (info) {
        const { whois_info } = info;
        const whoisAvailable = whois_info && Object.keys(whois_info).length > 0;
        const cc = whois_info?.country_code;
        const displayName = getClientDisplayName(info);
        const showInlineCc = Boolean(cc && (!isDetailed || !whoisAvailable));

        if (displayName) {
            nameContainer = (
                <div
                    className="logs__text logs__text--link logs__text--nowrap logs__text--client"
                    title={`${displayName} (${value})`}>
                    {showInlineCc && <span className="geo-cc-pill mr-1">{cc}</span>}
                    {displayName}&nbsp;<small>{`(${value})`}</small>
                </div>
            );
        } else if (showInlineCc) {
            nameContainer = (
                <div className="logs__text logs__text--link logs__text--nowrap logs__text--client" title={value}>
                    <span className="geo-cc-pill mr-1">{cc}</span>
                    {value}
                </div>
            );
        }

        if (isDetailed) {
            deviceMeta = getDeviceMetaBadge(String(value), info);
        }

        if (whoisAvailable && isDetailed) {
            whoisContainer = (
                <div className="logs__text logs__text--wrap logs__text--whois">{getFormattedWhois(whois_info)}</div>
            );
        }
    } else if (isDetailed) {
        deviceMeta = getDeviceMetaBadge(String(value), null);
    }

    return (
        <div className="client-cell-with-icon mw-100" title={value}>
            {showDeviceIcon && (
                <span className="client-cell-icon">
                    <DeviceTypeIcon deviceType={info?.device_type} />
                </span>
            )}
            <div className="logs__text logs__text--client client-cell-body mw-100">
                <Link to={`logs?search="${encodeURIComponent(value)}"`}>{nameContainer}</Link>
                {deviceMeta}
                {whoisContainer}
            </div>
        </div>
    );
};
