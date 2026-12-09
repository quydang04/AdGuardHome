import React, { useMemo, useState } from 'react';
import { Control, Controller, UseFormSetValue, useWatch } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import cn from 'classnames';

import { ServiceField } from './ServiceField';
import '../../Settings/Clients/Service.css';

export type BlockedService = {
    id: string;
    name: string;
    icon_svg: string;
    group_id?: string;
    rules?: string[];
};

type Props = {
    services: BlockedService[];
    control: Control<any>;
    setValue: UseFormSetValue<any>;
    disabled?: boolean;
    fieldTestIdPrefix: string;
    bulkTestIdPrefix: string;
};

const GROUP_ORDER = [
    'streaming',
    'social_network',
    'gaming',
    'messenger',
    'shopping',
    'news',
    'vpn',
    'ai',
    'dating',
    'hosting',
    'privacy',
    'software',
];

const GROUP_ICON_PATHS: Record<string, string> = {
    streaming: 'M8 5.14v14l11-7-11-7z',
    social_network:
        'M18 16.08c-.76 0-1.44.3-1.96.77L8.91 12.7a3.27 3.27 0 0 0 0-1.39l7.05-4.11A2.99 2.99 0 1 0 14 5c0 .24.04.47.09.7L7.04 9.81a3 3 0 1 0 0 4.38l7.12 4.16c-.05.21-.08.43-.08.65a2.92 2.92 0 1 0 3.92-2.92z',
    gaming:
        'M17.5 6h-11A5.5 5.5 0 0 0 1 11.5v2A4.5 4.5 0 0 0 5.5 18c1.55 0 2.94-.79 3.75-2h5.5c.81 1.21 2.2 2 3.75 2a4.5 4.5 0 0 0 4.5-4.5v-2A5.5 5.5 0 0 0 17.5 6zM9 12.5H7.5V14H6v-1.5H4.5V11H6V9.5h1.5V11H9v1.5zm6.5.5a1 1 0 1 1 0-2 1 1 0 0 1 0 2zm3-2a1 1 0 1 1 0-2 1 1 0 0 1 0 2z',
    messenger:
        'M12 2C6.48 2 2 5.92 2 10.75c0 2.75 1.46 5.21 3.76 6.82L4.9 21.5l4.02-2.01c.97.27 2.01.41 3.08.41 5.52 0 10-3.92 10-8.75S17.52 2 12 2zm-3.5 9.75a1.25 1.25 0 1 1 0-2.5 1.25 1.25 0 0 1 0 2.5zm3.5 0a1.25 1.25 0 1 1 0-2.5 1.25 1.25 0 0 1 0 2.5zm3.5 0a1.25 1.25 0 1 1 0-2.5 1.25 1.25 0 0 1 0 2.5z',
    shopping:
        'M7 18c-1.1 0-1.99.9-1.99 2S5.9 22 7 22s2-.9 2-2-.9-2-2-2zm10 0c-1.1 0-1.99.9-1.99 2s.89 2 1.99 2 2-.9 2-2-.9-2-2-2zM7.16 14.26l.03-.12.9-1.64h7.45c.75 0 1.41-.41 1.75-1.03L21 4.96 19.25 4H5.21l-.94-2H1v2h2l3.6 7.59-1.35 2.44C4.52 15.37 5.48 17 7 17h12v-2H7.42c-.14 0-.25-.11-.26-.25z',
    news:
        'M4 4h14a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H5a3 3 0 0 1-3-3V6a2 2 0 0 1 2-2zm2 4v4h5V8H6zm7 0v2h5V8h-5zm0 3v2h5v-2h-5zM6 14v2h12v-2H6z',
    vpn:
        'M12 2 4 5v6.09c0 5.05 3.41 9.76 8 10.91 4.59-1.15 8-5.86 8-10.91V5l-8-3zm0 5a2.5 2.5 0 0 1 2.5 2.5V11h.5a1 1 0 0 1 1 1v4a1 1 0 0 1-1 1H9a1 1 0 0 1-1-1v-4a1 1 0 0 1 1-1h.5V9.5A2.5 2.5 0 0 1 12 7zm0 1.5a1 1 0 0 0-1 1V11h2V9.5a1 1 0 0 0-1-1z',
    ai:
        'M12 2l2.09 6.26L20 10l-5.91 1.74L12 18l-2.09-6.26L4 10l5.91-1.74L12 2zm7 12l1.04 3.13L23 18l-2.96.87L19 22l-1.04-3.13L15 18l2.96-.87L19 14z',
    dating:
        'M12 21.35l-1.45-1.32C5.4 15.36 2 12.28 2 8.5 2 5.42 4.42 3 7.5 3c1.74 0 3.41.81 4.5 2.09C13.09 3.81 14.76 3 16.5 3 19.58 3 22 5.42 22 8.5c0 3.78-3.4 6.86-8.55 11.54L12 21.35z',
    hosting:
        'M19.35 10.04A7.49 7.49 0 0 0 12 4C9.11 4 6.6 5.64 5.35 8.04A5.994 5.994 0 0 0 0 14c0 3.31 2.69 6 6 6h13c2.76 0 5-2.24 5-5 0-2.64-2.05-4.78-4.65-4.96z',
    privacy:
        'M12 1 3 5v6c0 5.55 3.84 10.74 9 12 5.16-1.26 9-6.45 9-12V5l-9-4zm-1.5 14-3.5-3.5 1.41-1.41L10.5 12.17l5.09-5.09L17 8.5 10.5 15z',
    software:
        'M4 8h4V4H4v4zm6 12h4v-4h-4v4zm-6 0h4v-4H4v4zm0-6h4v-4H4v4zm6 0h4v-4h-4v4zm6-10v4h4V4h-4zm-6 4h4V4h-4v4zm6 6h4v-4h-4v4zm0 6h4v-4h-4v4z',
};

const PRIORITY_NAMES: Record<string, string[]> = {
    streaming: ['YouTube', 'Netflix', 'FPT Play', 'TV360', 'VTV Go'],
    social_network: ['Facebook', 'TikTok', 'Instagram', 'Threads', 'Discord'],
    gaming: ['Liên Quân Mobile', 'Roblox', 'Free Fire', 'PUBG Mobile', 'Tốc Chiến'],
    messenger: ['Zalo', 'Telegram (Web)', 'WhatsApp', 'Viber'],
    shopping: ['Shopee', 'Lazada', 'Tiki', 'Grab', 'Be'],
    news: ['VnExpress', 'Tuổi Trẻ', 'Thanh Niên', 'Dân Trí', 'Báo Mới'],
    vpn: ['1.1.1.1 WARP', 'iCloud Private Relay', 'NordVPN', 'ExpressVPN'],
};

const normalizeText = (value: string): string =>
    value
        .toLowerCase()
        .normalize('NFD')
        .replace(/[\u0300-\u036f]/g, '')
        .replace(/đ/g, 'd');

const formatServiceTooltip = (rules?: string[]): string => {
    if (!rules || rules.length === 0) {
        return '';
    }
    const clean = rules.slice(0, 6).map((r) => r.replace(/^\|\||\|/g, '').replace(/\^.*$/, ''));
    return rules.length > 6 ? `${clean.join(', ')} (+${rules.length - 6})` : clean.join(', ');
};

export const ServicesPicker = ({
    services,
    control,
    setValue,
    disabled,
    fieldTestIdPrefix,
    bulkTestIdPrefix,
}: Props) => {
    const { t } = useTranslation();
    const [searchQuery, setSearchQuery] = useState('');
    const [selectedCategory, setSelectedCategory] = useState<string | null>(null);
    const [blockedOnly, setBlockedOnly] = useState(false);
    const [showAllFlat, setShowAllFlat] = useState(false);

    const watchedValues = useWatch({
        control,
        name: 'blocked_services',
    }) as Record<string, boolean> | undefined;

    const blockedMap = watchedValues || {};

    const groups = useMemo(() => {
        const groupData = new Map<string, { items: BlockedService[]; blocked: number }>();
        services.forEach((svc) => {
            const gid = svc.group_id || 'other';
            const entry = groupData.get(gid) || { items: [], blocked: 0 };
            entry.items.push(svc);
            if (blockedMap[svc.id]) {
                entry.blocked += 1;
            }
            groupData.set(gid, entry);
        });

        const sortedIds = Array.from(groupData.keys()).sort((a, b) => {
            const idxA = GROUP_ORDER.indexOf(a);
            const idxB = GROUP_ORDER.indexOf(b);
            if (idxA !== -1 && idxB !== -1) {
                return idxA - idxB;
            }
            if (idxA !== -1) {
                return -1;
            }
            if (idxB !== -1) {
                return 1;
            }
            return a.localeCompare(b);
        });

        return sortedIds.map((id) => {
            const entry = groupData.get(id)!;
            const preferred = PRIORITY_NAMES[id] || [];
            const sortedNames = [...entry.items]
                .sort((a, b) => {
                    const pa = preferred.indexOf(a.name);
                    const pb = preferred.indexOf(b.name);
                    if (pa !== -1 && pb !== -1) {
                        return pa - pb;
                    }
                    if (pa !== -1) {
                        return -1;
                    }
                    if (pb !== -1) {
                        return 1;
                    }
                    return a.name.localeCompare(b.name);
                })
                .map((s) => s.name);

            const previewList = sortedNames.slice(0, 4);
            const preview =
                sortedNames.length > 4 ? `${previewList.join(', ')}...` : previewList.join(', ');

            return {
                id,
                total: entry.items.length,
                blocked: entry.blocked,
                preview,
            };
        });
    }, [services, blockedMap]);

    const totalBlocked = useMemo(
        () => services.reduce((acc, svc) => (blockedMap[svc.id] ? acc + 1 : acc), 0),
        [services, blockedMap],
    );

    const normalizedQuery = normalizeText(searchQuery.trim());
    const showCategoryHub =
        selectedCategory === null && !blockedOnly && !showAllFlat && normalizedQuery === '';

    const visibleServices = useMemo(
        () =>
            services.filter((svc) => {
                if (selectedCategory !== null && (svc.group_id || 'other') !== selectedCategory) {
                    return false;
                }
                if (blockedOnly && !blockedMap[svc.id]) {
                    return false;
                }
                if (!normalizedQuery) {
                    return true;
                }
                if (
                    normalizeText(svc.name).includes(normalizedQuery) ||
                    normalizeText(svc.id).includes(normalizedQuery)
                ) {
                    return true;
                }
                return (svc.rules || []).some((rule) => normalizeText(rule).includes(normalizedQuery));
            }),
        [services, selectedCategory, blockedOnly, blockedMap, normalizedQuery],
    );

    const isFiltered = selectedCategory !== null || blockedOnly || normalizedQuery !== '';

    const handleToggleVisible = (isSelected: boolean) => {
        const targets = isFiltered ? visibleServices : services;
        targets.forEach((svc) => {
            setValue(`blocked_services.${svc.id}`, isSelected, { shouldDirty: true });
        });
    };

    const handleResetFilters = () => {
        setSearchQuery('');
        setSelectedCategory(null);
        setBlockedOnly(false);
        setShowAllFlat(false);
    };

    const getGroupLabel = (groupId: string) =>
        t(`service_group_${groupId}`, { defaultValue: groupId });

    const activeGroupMeta = useMemo(
        () => (selectedCategory ? groups.find((g) => g.id === selectedCategory) : undefined),
        [groups, selectedCategory],
    );

    const renderGroupIcon = (groupId: string) => (
        <svg viewBox="0 0 24 24" aria-hidden="true">
            <path fill="currentColor" d={GROUP_ICON_PATHS[groupId] || GROUP_ICON_PATHS.software} />
        </svg>
    );

    return (
        <div className="services-browser">
            <div className="services-toolbar">
                <div className="services-search">
                    <svg className="services-search__icon" viewBox="0 0 24 24" aria-hidden="true">
                        <path
                            fill="currentColor"
                            d="M15.5 14h-.79l-.28-.27A6.47 6.47 0 0 0 16 9.5 6.5 6.5 0 1 0 9.5 16c1.61 0 3.09-.59 4.23-1.57l.27.28v.79l5 4.99L20.49 19l-4.99-5zm-6 0C7.01 14 5 11.99 5 9.5S7.01 5 9.5 5 14 7.01 14 9.5 11.99 14 9.5 14z"
                        />
                    </svg>
                    <input
                        type="text"
                        className="form-control services-search__input"
                        value={searchQuery}
                        onChange={(e) => setSearchQuery(e.target.value)}
                        placeholder={t('services_search_placeholder')}
                        disabled={disabled}
                    />
                    {searchQuery && (
                        <button
                            type="button"
                            className="services-search__clear"
                            onClick={() => setSearchQuery('')}
                            aria-label="Clear search"
                            disabled={disabled}>
                            &times;
                        </button>
                    )}
                </div>

                <div className="services-toolbar__actions">
                    <div className="services-toolbar__filters">
                        <span
                            className={cn('services-counter', {
                                'services-counter--active': totalBlocked > 0,
                            })}>
                            {t('services_count_blocked', { count: totalBlocked, total: services.length })}
                        </span>

                        <button
                            type="button"
                            className={cn('services-filter-toggle', {
                                'services-filter-toggle--active': blockedOnly,
                            })}
                            onClick={() => setBlockedOnly((prev) => !prev)}
                            disabled={disabled}>
                            {t('services_blocked_only')}
                        </button>

                        {selectedCategory === null && !blockedOnly && normalizedQuery === '' && (
                            <button
                                type="button"
                                className={cn('services-filter-toggle', {
                                    'services-filter-toggle--active-neutral': showAllFlat,
                                })}
                                onClick={() => setShowAllFlat((prev) => !prev)}
                                disabled={disabled}>
                                {t('services_view_all')}
                            </button>
                        )}
                    </div>

                    <div className="services-bulk-group">
                        <button
                            type="button"
                            data-testid={`${bulkTestIdPrefix}_block_all`}
                            className="btn btn-secondary services-bulk-btn"
                            disabled={disabled || (!showCategoryHub && visibleServices.length === 0)}
                            onClick={() => handleToggleVisible(true)}>
                            {t(isFiltered ? 'services_block_visible' : 'block_all')}
                        </button>

                        <button
                            type="button"
                            data-testid={`${bulkTestIdPrefix}_unblock_all`}
                            className="btn btn-secondary services-bulk-btn"
                            disabled={disabled || (!showCategoryHub && visibleServices.length === 0)}
                            onClick={() => handleToggleVisible(false)}>
                            {t(isFiltered ? 'services_unblock_visible' : 'unblock_all')}
                        </button>
                    </div>
                </div>
            </div>

            {totalBlocked > 0 && (
                <div className="services-hardlock-note">
                    <div className="services-hardlock-note__title">{t('services_hardlock_title')}</div>
                    <div className="services-hardlock-note__desc">{t('services_hardlock_desc')}</div>
                    <details className="services-router-hint">
                        <summary className="services-router-hint__summary">
                            {t('services_router_hint_title')}
                        </summary>
                        <div className="services-router-hint__body">{t('services_router_hint_desc')}</div>
                    </details>
                </div>
            )}

            {selectedCategory !== null && (
                <div className="services-cat-header">
                    <button
                        type="button"
                        className="services-back-btn"
                        onClick={() => {
                            setSelectedCategory(null);
                            setSearchQuery('');
                        }}>
                        <svg viewBox="0 0 24 24" aria-hidden="true">
                            <path
                                fill="currentColor"
                                d="M15.41 7.41 14 6l-6 6 6 6 1.41-1.41L10.83 12z"
                            />
                        </svg>
                        <span>{t('services_back_to_categories')}</span>
                    </button>

                    <div className="services-cat-header__title-wrap">
                        <span className={cn('services-cat-icon', `services-cat-icon--${selectedCategory}`)}>
                            {renderGroupIcon(selectedCategory)}
                        </span>
                        <div>
                            <div className="services-cat-header__title">{getGroupLabel(selectedCategory)}</div>
                            {activeGroupMeta && (
                                <div className="services-cat-header__sub">
                                    {activeGroupMeta.blocked > 0
                                        ? t('services_category_active', {
                                              blocked: activeGroupMeta.blocked,
                                              total: activeGroupMeta.total,
                                          })
                                        : t('services_category_none', { total: activeGroupMeta.total })}
                                </div>
                            )}
                        </div>
                    </div>
                </div>
            )}

            {showCategoryHub ? (
                <div className="services-categories">
                    {groups.map((grp) => (
                        <button
                            key={grp.id}
                            type="button"
                            className={cn('services-cat-card', {
                                'services-cat-card--has-blocked': grp.blocked > 0,
                            })}
                            onClick={() => setSelectedCategory(grp.id)}>
                            <span className={cn('services-cat-icon', `services-cat-icon--${grp.id}`)}>
                                {renderGroupIcon(grp.id)}
                            </span>

                            <div className="services-cat-card__body">
                                <div className="services-cat-card__title-row">
                                    <span className="services-cat-card__title">{getGroupLabel(grp.id)}</span>
                                    {grp.blocked > 0 && (
                                        <span className="services-cat-card__badge">{grp.blocked}</span>
                                    )}
                                </div>
                                <div
                                    className={cn('services-cat-card__status', {
                                        'services-cat-card__status--active': grp.blocked > 0,
                                    })}>
                                    {grp.blocked > 0
                                        ? t('services_category_active', {
                                              blocked: grp.blocked,
                                              total: grp.total,
                                          })
                                        : t('services_category_none', { total: grp.total })}
                                </div>
                                {grp.preview && (
                                    <div className="services-cat-card__preview">{grp.preview}</div>
                                )}
                            </div>

                            <svg className="services-cat-card__chevron" viewBox="0 0 24 24" aria-hidden="true">
                                <path
                                    fill="currentColor"
                                    d="M10 6 8.59 7.41 13.17 12l-4.58 4.59L10 18l6-6z"
                                />
                            </svg>
                        </button>
                    ))}
                </div>
            ) : visibleServices.length > 0 ? (
                <div className="services">
                    {visibleServices.map((service) => {
                        const groupText =
                            selectedCategory === null && service.group_id
                                ? getGroupLabel(service.group_id)
                                : '';
                        const rulesCount = service.rules ? service.rules.length : 0;
                        const rulesText =
                            rulesCount > 0 ? t('services_rules_count', { count: rulesCount }) : '';
                        const subtitle = [groupText, rulesText].filter(Boolean).join(' · ');

                        return (
                            <Controller
                                key={service.id}
                                name={`blocked_services.${service.id}`}
                                control={control}
                                render={({ field }) => (
                                    <ServiceField
                                        {...field}
                                        data-testid={`${fieldTestIdPrefix}_${service.id}`}
                                        placeholder={service.name}
                                        subtitle={subtitle}
                                        tooltip={formatServiceTooltip(service.rules)}
                                        disabled={disabled}
                                        icon={service.icon_svg}
                                    />
                                )}
                            />
                        );
                    })}
                </div>
            ) : (
                <div className="services-empty">
                    <div className="services-empty__text">{t('services_empty')}</div>
                    {isFiltered && (
                        <button
                            type="button"
                            className="btn btn-secondary btn-sm"
                            onClick={handleResetFilters}>
                            {t('services_reset_filters')}
                        </button>
                    )}
                </div>
            )}
        </div>
    );
};
