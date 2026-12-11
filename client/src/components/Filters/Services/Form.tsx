import React, { useEffect } from 'react';
import { Trans } from 'react-i18next';
import { useForm } from 'react-hook-form';

import { BlockedService, ServicesPicker } from './ServicesPicker';

export type { BlockedService };

type FormValues = {
    blocked_services: Record<string, boolean>;
};

interface FormProps {
    initialValues: FormValues;
    blockedServices: BlockedService[];
    onSubmit: (values: FormValues) => void;
    processing: boolean;
    processingSet: boolean;
}

export const Form = ({ initialValues, blockedServices, processing, processingSet, onSubmit }: FormProps) => {
    const {
        handleSubmit,
        control,
        setValue,
        reset,
        formState: { isSubmitting },
    } = useForm<FormValues>({
        mode: 'onBlur',
        shouldUnregister: false,
        defaultValues: initialValues,
    });

    useEffect(() => {
        reset(initialValues);
    }, [initialValues, reset]);

    return (
        <form onSubmit={handleSubmit(onSubmit)}>
            <div className="form__group">
                <ServicesPicker
                    services={blockedServices}
                    control={control}
                    setValue={setValue}
                    disabled={processing || processingSet}
                    fieldTestIdPrefix="blocked_services"
                    bulkTestIdPrefix="blocked_services"
                />
            </div>

            <div className="services-save-bar">
                <button
                    type="submit"
                    data-testid="blocked_services_save"
                    className="btn btn-success btn-standard btn-large"
                    disabled={isSubmitting || processing || processingSet}>
                    <Trans>save_btn</Trans>
                </button>
            </div>
        </form>
    );
};
