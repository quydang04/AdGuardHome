import React, { Component } from 'react';

// @ts-ignore FIXME: update react-table
import ReactTable from 'react-table';
import { withTranslation, Trans } from 'react-i18next';

import CellWrap from '../ui/CellWrap';
import { MODAL_TYPE } from '../../helpers/constants';

import { formatDetailedDateTime } from '../../helpers/helpers';

import { isValidAbsolutePath } from '../../helpers/form';
import { LOCAL_STORAGE_KEYS, LocalStorageHelper } from '../../helpers/localStorageHelper';

interface TableProps {
    filters: any[];
    loading: boolean;
    processingConfigFilter: boolean;
    toggleFilteringModal: (...args: unknown[]) => unknown;
    handleDelete: (...args: unknown[]) => unknown;
    toggleFilter: (...args: unknown[]) => unknown;
    t: (...args: unknown[]) => string;
    whitelist?: boolean;
    // Multi-select props
    selectedUrls?: Set<string>;
    onToggleSelect?: (url: string) => void;
    onSelectAll?: () => void;
    onDeselectAll?: () => void;
}

class Table extends Component<TableProps> {
    getDateCell = (row: any) => CellWrap(row, formatDetailedDateTime);

    renderToggle = ({ original }: any) => {
        const { processingConfigFilter, toggleFilter } = this.props;
        const { url, name, enabled } = original;
        const data = { name, url, enabled: !enabled };

        return (
            <label className="custom-switch" style={{ margin: 0 }}>
                <input
                    type="checkbox"
                    className="custom-switch-input"
                    onChange={() => toggleFilter(url, data)}
                    checked={enabled}
                    disabled={processingConfigFilter}
                />
                <span className="custom-switch-indicator" />
            </label>
        );
    };

    renderSelectCheckbox = ({ original }: any) => {
        const { selectedUrls, onToggleSelect } = this.props;
        const { url } = original;
        const checked = selectedUrls ? selectedUrls.has(url) : false;

        return (
            <label className="checkbox checkbox--single">
                <input
                    type="checkbox"
                    className="checkbox__input"
                    onChange={() => onToggleSelect && onToggleSelect(url)}
                    checked={checked}
                />
                <span className="checkbox__label" />
            </label>
        );
    };

    renderSelectHeader = () => {
        const { filters, selectedUrls, onSelectAll, onDeselectAll, t } = this.props;
        const total = filters.length;
        const selected = selectedUrls ? selectedUrls.size : 0;
        const allSelected = total > 0 && selected === total;
        const someSelected = selected > 0 && selected < total;

        return (
            <label
                className="checkbox checkbox--single"
                title={t(allSelected ? 'deselect_all' : 'select_all') as string}
                style={{ margin: 0 }}>
                <input
                    type="checkbox"
                    className="checkbox__input"
                    onChange={() => (allSelected ? onDeselectAll && onDeselectAll() : onSelectAll && onSelectAll())}
                    checked={allSelected}
                    ref={(el) => {
                        if (el) el.indeterminate = someSelected;
                    }}
                />
                <span className="checkbox__label" />
            </label>
        );
    };

    getColumns() {
        const { t, toggleFilteringModal, handleDelete } = this.props;

        const selectCol = {
            id: 'select',
            Header: this.renderSelectHeader,
            Cell: this.renderSelectCheckbox,
            width: 40,
            minWidth: 40,
            className: 'text-center',
            headerClassName: 'text-center',
            resizable: false,
            sortable: false,
        };

        const mainCols = [
            {
                Header: <Trans>enabled_table_header</Trans>,
                accessor: 'enabled',
                Cell: this.renderToggle,
                width: 82,
                minWidth: 82,
                className: 'text-center',
                headerClassName: 'text-center',
                resizable: false,
            },
            {
                Header: <Trans>name_table_header</Trans>,
                accessor: 'name',
                minWidth: 145,
                Cell: CellWrap,
            },
            {
                Header: <Trans>list_url_table_header</Trans>,
                accessor: 'url',
                minWidth: 140,
                // eslint-disable-next-line react/prop-types
                Cell: ({ value }: any) => (
                    <div className="logs__row o-hidden">
                        {isValidAbsolutePath(value) ? (
                            <span className="logs__text" title={value}>
                                {value}
                            </span>
                        ) : (
                            <a
                                href={value}
                                target="_blank"
                                rel="noopener noreferrer"
                                className="link logs__text"
                                title={value}>
                                {value}
                            </a>
                        )}
                    </div>
                ),
            },
            {
                Header: <Trans>rules_count_table_header</Trans>,
                accessor: 'rulesCount',
                className: 'text-center',
                headerClassName: 'text-center',
                width: 90,
                minWidth: 88,
                Cell: (props: any) => (
                    <span className="font-weight-semibold">{props.value.toLocaleString()}</span>
                ),
            },
            {
                Header: <Trans>last_time_updated_table_header</Trans>,
                accessor: 'lastUpdated',
                className: 'text-center',
                headerClassName: 'text-center',
                width: 136,
                minWidth: 130,
                Cell: this.getDateCell,
            },
            {
                Header: <Trans>actions_table_header</Trans>,
                accessor: 'actions',
                className: 'text-center',
                headerClassName: 'text-center',
                width: 86,
                minWidth: 86,
                sortable: false,
                resizable: false,
                Cell: (row: any) => {
                    const { original } = row;
                    const { url } = original;

                    return (
                        <div className="logs__row logs__row--center">
                            <button
                                type="button"
                                className="btn btn-icon btn-outline-primary btn-sm mr-2"
                                title={t('edit_table_action')}
                                onClick={() =>
                                    toggleFilteringModal({
                                        type: MODAL_TYPE.EDIT_FILTERS,
                                        url,
                                    })
                                }>
                                <svg className="icons icon12">
                                    <use xlinkHref="#edit" />
                                </svg>
                            </button>

                            <button
                                type="button"
                                className="btn btn-icon btn-outline-secondary btn-sm"
                                onClick={() => handleDelete(url)}
                                title={t('delete_table_action')}>
                                <svg className="icons icon12">
                                    <use xlinkHref="#delete" />
                                </svg>
                            </button>
                        </div>
                    );
                },
            },
        ];

        return [selectCol, ...mainCols];
    }

    render() {
        const { loading, filters, t, whitelist } = this.props;

        const localStorageKey = whitelist
            ? LOCAL_STORAGE_KEYS.ALLOWLIST_PAGE_SIZE
            : LOCAL_STORAGE_KEYS.BLOCKLIST_PAGE_SIZE;

        return (
            <ReactTable
                data={filters}
                columns={this.getColumns()}
                className="-highlight card-table-overflow"
                showPagination
                defaultPageSize={LocalStorageHelper.getItem(localStorageKey) || 10}
                onPageSizeChange={(size: any) => LocalStorageHelper.setItem(localStorageKey, size)}
                loading={loading}
                minRows={6}
                ofText="/"
                previousText={t('previous_btn')}
                nextText={t('next_btn')}
                pageText={t('page_table_footer_text')}
                rowsText={t('rows_table_footer_text')}
                loadingText={t('loading_table_status')}
                noDataText={whitelist ? t('no_whitelist_added') : t('no_blocklist_added')}
            />
        );
    }
}

export default withTranslation()(Table);
