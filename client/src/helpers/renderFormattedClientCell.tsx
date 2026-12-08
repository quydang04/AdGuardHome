import React from 'react';

import { Link } from 'react-router-dom';

import { normalizeWhois } from './helpers';
import { WHOIS_ICONS } from './constants';
import { DeviceTypeIcon } from '../components/Dashboard/MobileStatsList';

const getFormattedWhois = (whois: any) => {
    const whoisInfo = normalizeWhois(whois);
    return Object.keys(whoisInfo).map((key) => {
        const icon = WHOIS_ICONS[key];
        return (
            <span className="logs__whois text-muted" key={key} title={whoisInfo[key]}>
                {icon && (
                    <>
                        <svg className="logs__whois-icon icons icon--18">
                            <use xlinkHref={`#${icon}`} />
                        </svg>
                        &nbsp;
                    </>
                )}
                {whoisInfo[key]}
            </span>
        );
    });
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

const getDeviceMetaBadge = (value: string, info: any) => {
    const parts: string[] = [];
    if (info?.vendor) {
        parts.push(info.vendor);
    } else if (info?.randomized_mac) {
        parts.push('Private MAC');
    }
    if (info?.mac) {
        parts.push(info.mac);
    }
    if (info?.source && info.source !== 'persistent') {
        parts.push(info.source);
    }

    const netTag =
        value === '127.0.0.1' || value === '::1'
            ? 'Localhost'
            : isPrivateOrLocalIP(String(value))
              ? 'LAN'
              : '';

    if (parts.length === 0 && !netTag) {
        return null;
    }

    return (
        <span className="client-device-meta" title={[netTag, ...parts].filter(Boolean).join(' · ')}>
            {netTag && <span className="client-net-pill">{netTag}</span>}
            {parts.length > 0 && (
                <span>
                    {parts[0]}
                    {info?.mac && parts[0] !== info.mac && (
                        <span className="client-device-mac"> ({info.mac})</span>
                    )}
                    {info?.source && info.source !== 'persistent' && (
                        <span className="client-device-source"> · {info.source}</span>
                    )}
                </span>
            )}
        </span>
    );
};

export const renderFormattedClientCell = (value: any, info: any, isDetailed = false, isLogs = false) => {
    let whoisContainer = null;
    let nameContainer = value;
    let deviceMeta = null;
    const showDeviceIcon = isDetailed && !isLogs;

    if (info) {
        const { name, whois_info, vendor, randomized_mac } = info;
        const whoisAvailable = whois_info && Object.keys(whois_info).length > 0;
        const cc = whois_info?.country_code;
        const displayName = name || vendor || (randomized_mac ? 'Private MAC' : '');

        if (displayName) {
            const nameValue = (
                <div
                    className="logs__text logs__text--link logs__text--nowrap logs__text--client"
                    title={`${displayName} (${value})`}>
                    {cc && <span className="geo-cc-pill mr-1">{cc}</span>}
                    {displayName}&nbsp;<small>{`(${value})`}</small>
                </div>
            );

            if (!isLogs) {
                nameContainer = nameValue;
            } else {
                nameContainer = !whoisAvailable && isDetailed ? <small title={value}>{value}</small> : nameValue;
            }
        } else if (cc) {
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
            <div className="logs__text logs__text--client mw-100">
                <Link to={`logs?search="${encodeURIComponent(value)}"`}>{nameContainer}</Link>
                {deviceMeta}
                {whoisContainer}
            </div>
        </div>
    );
};
