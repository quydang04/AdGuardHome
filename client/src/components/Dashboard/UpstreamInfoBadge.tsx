import React from 'react';
import Tooltip from '../ui/Tooltip';
import { useTranslation } from 'react-i18next';

export interface UpstreamGeoInfo {
    upstream: string;
    provider?: string;
    pop?: string;
    server_id?: string;
    city?: string;
    region?: string;
    country?: string;
    country_code?: string;
    isp?: string;
    asn?: string;
    resolved_ip?: string;
    method?: string;
}

interface UpstreamInfoBadgeProps {
    info?: UpstreamGeoInfo;
}

export const UpstreamInfoBadge = ({ info }: UpstreamInfoBadgeProps) => {
    const { t } = useTranslation();

    if (!info) {
        return null;
    }

    const { provider, pop, server_id, city, region, country, country_code, isp, asn, resolved_ip } = info;
    const locationParts = [city, country_code || country].filter(Boolean);
    const hasMeta = Boolean(provider || pop || locationParts.length > 0 || isp || server_id);

    if (!hasMeta) {
        return null;
    }

    const tooltipContent = (
        <div className="popover__list upstream-meta-tooltip">
            {provider && (
                <div className="tooltip-custom__content-item">
                    {t('upstream_provider_label', 'Provider')}: <strong>{provider}</strong>
                </div>
            )}
            {pop && (
                <div className="tooltip-custom__content-item">
                    {t('upstream_datacenter_label', 'Datacenter / PoP')}: <strong>{pop}</strong>
                </div>
            )}
            {server_id && (
                <div className="tooltip-custom__content-item">
                    {t('upstream_server_id_label', 'Server ID')}: <strong>{server_id}</strong>
                </div>
            )}
            {(city || region || country) && (
                <div className="tooltip-custom__content-item">
                    {t('upstream_location_label', 'Location')}:{' '}
                    <strong>{[city, region, country].filter(Boolean).join(', ')}</strong>
                </div>
            )}
            {(isp || asn) && (
                <div className="tooltip-custom__content-item">
                    {t('upstream_network_label', 'Network')}:{' '}
                    <strong>{[isp, asn].filter(Boolean).join(' · ')}</strong>
                </div>
            )}
            {resolved_ip && (
                <div className="tooltip-custom__content-item">
                    {t('upstream_resolved_ip_label', 'Resolved IP')}: <strong>{resolved_ip}</strong>
                </div>
            )}
        </div>
    );

    return (
        <Tooltip content={tooltipContent} placement="top" className="tooltip-container tooltip-custom--wide">
            <span className="upstream-meta-row">
                {country_code && <span className="geo-cc-pill">{country_code}</span>}
                {pop && <span className="upstream-pop-pill">{pop}</span>}
                {locationParts.length > 0 && (
                    <span className="upstream-meta-text">{locationParts.join(', ')}</span>
                )}
                {provider && !locationParts.length && <span className="upstream-meta-text">{provider}</span>}
                {(provider || isp) && locationParts.length > 0 && (
                    <span className="upstream-meta-provider">
                        · {provider || isp}
                    </span>
                )}
            </span>
        </Tooltip>
    );
};
