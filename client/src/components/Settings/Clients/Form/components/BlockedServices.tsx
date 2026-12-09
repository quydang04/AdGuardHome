import React from 'react';
import { useTranslation } from 'react-i18next';
import { Controller, useFormContext } from 'react-hook-form';
import { ClientForm } from '../types';
import { BlockedService } from '../../../../Filters/Services/Form';
import { ServiceField } from '../../../../Filters/Services/ServiceField';
import { ServicesPicker } from '../../../../Filters/Services/ServicesPicker';

type Props = {
    services: BlockedService[];
};

export const BlockedServices = ({ services }: Props) => {
    const { t } = useTranslation();
    const { setValue, watch, control } = useFormContext<ClientForm>();

    const useGlobalServices = watch('use_global_blocked_services');

    return (
        <div title={t('block_services')}>
            <div className="form__group">
                <Controller
                    name="use_global_blocked_services"
                    control={control}
                    render={({ field }) => (
                        <ServiceField
                            {...field}
                            data-testid="clients_use_global_blocked_services"
                            placeholder={t('blocked_services_global')}
                            className="service--global"
                        />
                    )}
                />

                {services.length > 0 && (
                    <ServicesPicker
                        services={services}
                        control={control}
                        setValue={setValue}
                        disabled={useGlobalServices}
                        fieldTestIdPrefix="clients_service"
                        bulkTestIdPrefix="clients"
                    />
                )}
            </div>
        </div>
    );
};
