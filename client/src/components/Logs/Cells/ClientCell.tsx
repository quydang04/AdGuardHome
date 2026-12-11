import React, { useState } from 'react';
import { shallowEqual, useDispatch, useSelector } from 'react-redux';
import { nanoid } from 'nanoid';
import classNames from 'classnames';
import { useTranslation } from 'react-i18next';

import { useHistory } from 'react-router-dom';

import { checkFiltered, getBlockingClientName } from '../../../helpers/helpers';
import { BLOCK_ACTIONS } from '../../../helpers/constants';

import { toggleBlocking, toggleBlockingForClient } from '../../../actions';

import IconTooltip from './IconTooltip';

import { renderFormattedClientCell } from '../../../helpers/renderFormattedClientCell';
import { toggleClientBlock } from '../../../actions/access';
import { getBlockClientInfo } from './helpers';
import { getStats } from '../../../actions/stats';
import { updateLogs } from '../../../actions/queryLogs';
import { confirmDialog } from '../../ui/ConfirmModal';
import { RootState } from '../../../initialState';

interface ClientCellProps {
    client: string;
    client_id?: string;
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
            city?: string;
            orgname?: string;
        };
        disallowed: boolean;
        disallowed_rule: string;
    };
    domain: string;
    reason: string;
}

const ClientCell = ({ client, client_id, client_info, domain, reason }: ClientCellProps) => {
    const { t } = useTranslation();
    const dispatch = useDispatch();
    const history = useHistory();

    const autoClients = useSelector((state: RootState) => state.dashboard.autoClients, shallowEqual);

    const isDetailed = useSelector((state: RootState) => state.queryLogs.isDetailed);

    const allowedClients = useSelector((state: RootState) => state.access.allowed_clients, shallowEqual);
    const [isOptionsOpened, setOptionsOpened] = useState(false);

    const autoClient = autoClients.find((ac: any) => ac.ip === client);

    const clients = useSelector((state: RootState) => state.dashboard.clients);
    const source = client_info?.source || autoClient?.source;
    const vendor = client_info?.vendor || autoClient?.vendor;
    const model = client_info?.model || autoClient?.model;
    const mac = client_info?.mac || autoClient?.mac;
    const deviceType = client_info?.device_type || autoClient?.device_type;
    const randomizedMac = Boolean(client_info?.randomized_mac ?? autoClient?.randomized_mac);
    const clientName = client_info?.name || autoClient?.name || client_id;
    const clientInfo = {
        ...(client_info || {}),
        whois_info: client_info?.whois,
        name: clientName || '',
        vendor,
        model,
        mac,
        device_type: deviceType,
        source,
        randomized_mac: randomizedMac,
    };

    const id = nanoid();

    const data = {
        address: client,
        name: clientName,
        vendor_label: vendor,
        device_model_label: model,
        device_type_label: deviceType ? t(`device_type_${deviceType}`, deviceType) : undefined,
        mac_address_label: mac ? (randomizedMac ? `${mac} (${t('private_mac_label')})` : mac) : undefined,
        country: client_info?.whois?.country,
        city: client_info?.whois?.city,
        network: client_info?.whois?.orgname,
        source_label: source,
    };

    const processedData = Object.entries(data);

    const isFiltered = checkFiltered(reason);

    const clientIds = clients.map((c: any) => c.ids).flat();

    const nameClass = 'logs__client-wrap o-hidden d-flex flex-column';

    const hintClass = 'icons icon--20 logs__question icon--lightgray';

    const renderBlockingButton = (isFiltered: any, domain: any) => {
        const buttonType = isFiltered ? BLOCK_ACTIONS.UNBLOCK : BLOCK_ACTIONS.BLOCK;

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

        const onClick = async () => {
            await dispatch(toggleBlocking(buttonType, domain));
            await dispatch(getStats());
            setOptionsOpened(false);
        };

        const BUTTON_OPTIONS = [
            {
                name: buttonType,
                onClick,
                className: isFiltered ? 'bg--green' : 'bg--danger',
            },
            {
                name: blockingForClientKey,
                onClick: () => {
                    dispatch(toggleBlockingForClient(buttonType, domain, clientNameBlockingFor));
                    setOptionsOpened(false);
                },
            },
            {
                name: blockingClientKey,
                onClick: async () => {
                    const isDisallowed = Boolean(client_info?.disallowed);
                    const confirmed = await confirmDialog({
                        title: t(isDisallowed ? 'unblock_client' : 'block_client'),
                        message: confirmMessage,
                        confirmText: t(isDisallowed ? 'unblock_client' : 'block_client'),
                        variant: isDisallowed ? 'success' : 'danger',
                    });
                    if (confirmed) {
                        await dispatch(
                            toggleClientBlock(
                                client,
                                client_info?.disallowed || false,
                                client_info?.disallowed_rule || '',
                            ),
                        );
                        await dispatch(updateLogs());
                        setOptionsOpened(false);
                    }
                },
                disabled: lastRuleInAllowlist,
            },
        ];

        if (!clientIds.includes(client)) {
            BUTTON_OPTIONS.push({
                name: 'add_persistent_client',
                onClick: () => {
                    history.push(`/clients?clientId=${encodeURIComponent(client)}`);
                },
            });
        }

        const getOptions = (options: any) => {
            if (options.length === 0) {
                return null;
            }

            return (
                <>
                    {options.map(({ name, onClick, disabled, className }: any) => (
                        <button
                            key={name}
                            className={classNames('button-action--arrow-option px-4 py-1', className)}
                            onClick={onClick}
                            disabled={disabled}>
                            {t(name)}
                        </button>
                    ))}
                </>
            );
        };

        const content = getOptions(BUTTON_OPTIONS);

        const containerClass = classNames('button-action__container', {
            'button-action__container--detailed': isDetailed,
        });

        return (
            <div className={containerClass}>
                <button type="button" className="btn btn-icon btn-sm px-0" onClick={() => setOptionsOpened(true)}>
                    <svg className="icon24 icon--lightgray button-action__icon">
                        <use xlinkHref="#bullets" />
                    </svg>
                </button>
                {isOptionsOpened && (
                    <IconTooltip
                        className="icon24"
                        tooltipClass="button-action--arrow-option-container"
                        xlinkHref="bullets"
                        triggerClass="btn btn-icon btn-sm px-0 button-action__hidden-trigger"
                        content={content}
                        placement="bottom-end"
                        trigger="click"
                        onVisibilityChange={setOptionsOpened}
                        defaultTooltipShown={true}
                        delayHide={0}
                    />
                )}
            </div>
        );
    };

    return (
        <div className="o-hidden h-100 logs__cell logs__cell--client" role="gridcell">
            <IconTooltip
                className={hintClass}
                columnClass="grid grid--limited"
                tooltipClass="px-5 pb-5 pt-4"
                xlinkHref="question"
                contentItemClass="text-truncate key-colon o-hidden"
                title="client_details"
                content={processedData}
                placement="bottom"
            />

            <div className={nameClass}>
                <div data-tip={true} data-for={id}>
                    {renderFormattedClientCell(client, clientInfo, isDetailed, true)}
                </div>
            </div>
            {renderBlockingButton(isFiltered, domain)}
        </div>
    );
};

export default ClientCell;
