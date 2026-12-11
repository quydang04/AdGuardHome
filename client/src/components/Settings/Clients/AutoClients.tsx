import React, { Component } from 'react';
import { withTranslation } from 'react-i18next';

// @ts-ignore FIXME: update react-table
import ReactTable from 'react-table';

import Card from '../../ui/Card';

import whoisCell from './whoisCell';

import LogsSearchLink from '../../ui/LogsSearchLink';
import { DeviceTypeIcon } from '../../Dashboard/MobileStatsList';

import { sortIp, formatNumber } from '../../../helpers/helpers';
import { LocalStorageHelper, LOCAL_STORAGE_KEYS } from '../../../helpers/localStorageHelper';
import { TABLES_MIN_ROWS } from '../../../helpers/constants';

const COLUMN_MIN_WIDTH = 170;

const isPrivateOrLocal = (ip: string): boolean =>
    ip === '127.0.0.1' ||
    ip === '::1' ||
    ip.startsWith('10.') ||
    ip.startsWith('192.168.') ||
    /^172\.(1[6-9]|2\d|3[01])\./.test(ip) ||
    ip.startsWith('fc') ||
    ip.startsWith('fd') ||
    ip.startsWith('fe80:');

interface AutoClientsProps {
    t: (...args: unknown[]) => string;
    autoClients: any[];
    normalizedTopClients: any;
}

class AutoClients extends Component<AutoClientsProps> {
    columns = [
        {
            Header: this.props.t('table_client'),
            accessor: 'ip',
            minWidth: 165,
            sortMethod: sortIp,
            Cell: (row: any) => {
                const { value, original } = row;
                const mac = original?.mac;
                const randomized = Boolean(original?.randomized_mac);

                return (
                    <div className="logs__row o-hidden">
                        <div className="logs__text">
                            <div title={value}>{value}</div>
                            {mac && (
                                <div className="client-device-meta">
                                    <span className="client-device-mac" title={mac}>
                                        {mac}
                                    </span>
                                    {randomized && !original?.vendor && (
                                        <span className="client-net-pill client-net-pill--muted">
                                            {this.props.t('private_mac_label')}
                                        </span>
                                    )}
                                </div>
                            )}
                        </div>
                    </div>
                );
            },
        },
        {
            Header: this.props.t('table_name'),
            accessor: 'name',
            minWidth: 200,
            Cell: (row: any) => {
                const { value, original } = row;
                const model = original?.model;
                const devType = original?.device_type;
                const typeLabel = devType ? this.props.t(`device_type_${devType}`, devType) : '';
                const subtitle = [model, typeLabel].filter(Boolean).join(' · ');

                return (
                    <div className="logs__row o-hidden">
                        <div className="client-cell-with-icon align-items-center mw-100">
                            <span className="client-cell-icon mt-0">
                                <DeviceTypeIcon deviceType={devType} />
                            </span>
                            <div className="logs__text mw-100">
                                <div className="text-truncate" title={value || '–'}>
                                    {value || '–'}
                                </div>
                                {subtitle && (
                                    <div className="client-device-meta text-truncate" title={subtitle}>
                                        {subtitle}
                                    </div>
                                )}
                            </div>
                        </div>
                    </div>
                );
            },
        },
        {
            Header: this.props.t('vendor_label'),
            accessor: 'vendor',
            minWidth: 150,
            Cell: (row: any) => {
                const { value, original } = row;
                if (value) {
                    return (
                        <div className="logs__row o-hidden">
                            <div className="logs__text text-truncate" title={value}>
                                {value}
                            </div>
                        </div>
                    );
                }
                if (original?.randomized_mac) {
                    return (
                        <div className="logs__row o-hidden">
                            <span className="client-net-pill client-net-pill--muted">
                                {this.props.t('private_mac_label')}
                            </span>
                        </div>
                    );
                }

                return <div className="logs__row o-hidden">–</div>;
            },
        },
        {
            Header: this.props.t('source_label'),
            accessor: 'source',
            minWidth: 120,
            Cell: (row: any) => (
                <div className="logs__row o-hidden">
                    <div className="logs__text" title={row.value || '–'}>
                        {row.value || '–'}
                    </div>
                </div>
            ),
        },
        {
            Header: this.props.t('whois'),
            accessor: 'whois_info',
            minWidth: COLUMN_MIN_WIDTH,
            Cell: (row: any) => {
                const { value, original } = row;
                if (value && Object.keys(value).length > 0) {
                    return whoisCell(this.props.t)(row);
                }
                if (original?.ip && isPrivateOrLocal(String(original.ip))) {
                    return (
                        <div className="logs__row o-hidden">
                            <span className="client-net-pill">
                                {original.ip === '127.0.0.1' || original.ip === '::1' ? 'Localhost' : 'LAN'}
                            </span>
                        </div>
                    );
                }

                return <div className="logs__row o-hidden">–</div>;
            },
        },
        {
            Header: this.props.t('requests_count'),
            accessor: (row: any) => this.props.normalizedTopClients.auto[row.ip] || 0,
            sortMethod: (a: any, b: any) => b - a,
            id: 'statistics',
            minWidth: 140,
            Cell: (row: any) => {
                const { value: clientStats } = row;

                if (clientStats) {
                    return (
                        <div className="logs__row">
                            <div className="logs__text" title={clientStats}>
                                <LogsSearchLink search={row.original.ip}>{formatNumber(clientStats)}</LogsSearchLink>
                            </div>
                        </div>
                    );
                }

                return '–';
            },
        },
    ];

    render() {
        const { t, autoClients } = this.props;

        return (
            <Card
                title={t('auto_clients_title')}
                subtitle={t('auto_clients_desc')}
                bodyType="card-body box-body--settings">
                <ReactTable
                    data={autoClients || []}
                    columns={this.columns}
                    defaultSorted={[
                        {
                            id: 'statistics',
                            asc: true,
                        },
                    ]}
                    className="-striped -highlight card-table-overflow"
                    showPagination
                    defaultPageSize={LocalStorageHelper.getItem(LOCAL_STORAGE_KEYS.AUTO_CLIENTS_PAGE_SIZE) || 10}
                    onPageSizeChange={(size: any) =>
                        LocalStorageHelper.setItem(LOCAL_STORAGE_KEYS.AUTO_CLIENTS_PAGE_SIZE, size)
                    }
                    minRows={TABLES_MIN_ROWS}
                    ofText="/"
                    previousText={t('previous_btn')}
                    nextText={t('next_btn')}
                    pageText={t('page_table_footer_text')}
                    rowsText={t('rows_table_footer_text')}
                    loadingText={t('loading_table_status')}
                    noDataText={t('clients_not_found')}
                />
            </Card>
        );
    }
}

export default withTranslation()(AutoClients);
