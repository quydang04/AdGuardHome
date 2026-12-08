import React from 'react';
import { useForm, Controller, FormProvider } from 'react-hook-form';
import { useTranslation } from 'react-i18next';
import { validateBulkFilterUrls, validatePath, validateRequiredValue } from '../../helpers/validators';

import { MODAL_OPEN_TIMEOUT, MODAL_TYPE } from '../../helpers/constants';
import filtersCatalog from '../../helpers/filters/filters';
import { FiltersList } from './FiltersList';
import { Input } from '../ui/Controls/Input';
import { Textarea } from '../ui/Controls/Textarea';

type FormValues = {
    enabled: boolean;
    name: string;
    url: string;
    bulkUrls?: string;
};

const defaultValues: FormValues = {
    enabled: true,
    name: '',
    url: '',
    bulkUrls: '',
};

type Props = {
    closeModal: () => void;
    onSubmit: (values: FormValues) => void;
    processingAddFilter: boolean;
    processingConfigFilter: boolean;
    whitelist?: boolean;
    modalType: string;
    toggleFilteringModal: ({ type }: { type?: keyof typeof MODAL_TYPE }) => void;
    selectedSources?: Record<string, boolean>;
    initialValues?: FormValues;
    canChooseFromCatalog?: boolean;
};

export const Form = ({
    closeModal,
    processingAddFilter,
    processingConfigFilter,
    whitelist,
    modalType,
    toggleFilteringModal,
    selectedSources,
    onSubmit,
    initialValues,
    canChooseFromCatalog = true,
}: Props) => {
    const { t } = useTranslation();

    const methods = useForm({
        defaultValues: {
            ...defaultValues,
            ...initialValues,
        },
        mode: 'onBlur',
    });
    const { handleSubmit, control } = methods;

    const openModal = (modalType: keyof typeof MODAL_TYPE, timeout = MODAL_OPEN_TIMEOUT) => {
        toggleFilteringModal(undefined);
        setTimeout(() => toggleFilteringModal({ type: modalType }), timeout);
    };

    const openFilteringListModal = () => {
        if (!canChooseFromCatalog) {
            return;
        }
        openModal('CHOOSE_FILTERING_LIST');
    };

    const openAddFiltersModal = () => openModal('ADD_FILTERS');

    const openAddFiltersBulkModal = () => openModal('ADD_FILTERS_BULK');

    const showSingleFilterFields =
        modalType !== MODAL_TYPE.CHOOSE_FILTERING_LIST &&
        modalType !== MODAL_TYPE.SELECT_MODAL_TYPE &&
        modalType !== MODAL_TYPE.ADD_FILTERS_BULK;

    const showBulkFilterFields = modalType === MODAL_TYPE.ADD_FILTERS_BULK;

    const bulkButtonKey = whitelist ? 'add_multiple_allowlists' : 'add_multiple_blocklists';
    const bulkHintKey = whitelist ? 'bulk_allowlist_hint' : 'bulk_blocklist_hint';
    const bulkPlaceholderKey = whitelist ? 'bulk_allowlist_placeholder' : 'bulk_blocklist_placeholder';

    return (
        <FormProvider {...methods}>
            <form onSubmit={handleSubmit(onSubmit)}>
                <div className="modal-body modal-body--filters">
                    {modalType === MODAL_TYPE.SELECT_MODAL_TYPE && (
                        <div className="filters-select-buttons">
                            {canChooseFromCatalog && (
                                <button
                                    type="button"
                                    onClick={openFilteringListModal}
                                    className="filters-select-option filters-select-option--primary">
                                    <span className="filters-select-option__icon" aria-hidden="true">
                                        <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
                                            <line x1="8" y1="6" x2="21" y2="6" />
                                            <line x1="8" y1="12" x2="21" y2="12" />
                                            <line x1="8" y1="18" x2="21" y2="18" />
                                            <line x1="3" y1="6" x2="3.01" y2="6" />
                                            <line x1="3" y1="12" x2="3.01" y2="12" />
                                            <line x1="3" y1="18" x2="3.01" y2="18" />
                                        </svg>
                                    </span>
                                    <span className="filters-select-option__text">
                                        <span className="filters-select-option__title">{t('choose_from_list')}</span>
                                        <span className="filters-select-option__desc">{t('choose_from_list_desc')}</span>
                                    </span>
                                    <span className="filters-select-option__arrow" aria-hidden="true">›</span>
                                </button>
                            )}

                            <button
                                type="button"
                                onClick={openAddFiltersModal}
                                className="filters-select-option">
                                <span className="filters-select-option__icon" aria-hidden="true">
                                    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
                                        <path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71" />
                                        <path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71" />
                                    </svg>
                                </span>
                                <span className="filters-select-option__text">
                                    <span className="filters-select-option__title">{t('add_custom_list')}</span>
                                    <span className="filters-select-option__desc">{t('add_custom_list_desc')}</span>
                                </span>
                                <span className="filters-select-option__arrow" aria-hidden="true">›</span>
                            </button>

                            <button
                                type="button"
                                onClick={openAddFiltersBulkModal}
                                className="filters-select-option">
                                <span className="filters-select-option__icon" aria-hidden="true">
                                    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
                                        <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z" />
                                        <polyline points="14 2 14 8 20 8" />
                                        <line x1="12" y1="18" x2="12" y2="12" />
                                        <line x1="9" y1="15" x2="15" y2="15" />
                                    </svg>
                                </span>
                                <span className="filters-select-option__text">
                                    <span className="filters-select-option__title">{t(bulkButtonKey)}</span>
                                    <span className="filters-select-option__desc">{t('add_multiple_lists_desc')}</span>
                                </span>
                                <span className="filters-select-option__arrow" aria-hidden="true">›</span>
                            </button>
                        </div>
                    )}
                    {modalType === MODAL_TYPE.CHOOSE_FILTERING_LIST && (
                        <FiltersList
                            categories={filtersCatalog.categories}
                            filters={filtersCatalog.filters}
                            selectedSources={selectedSources}
                        />
                    )}
                    {showSingleFilterFields && (
                        <>
                            <div className="form__group">
                                <Controller
                                    name="name"
                                    control={control}
                                    render={({ field, fieldState }) => (
                                        <Input
                                            {...field}
                                            type="text"
                                            data-testid="filters_name"
                                            placeholder={t('enter_name_hint')}
                                            error={fieldState.error?.message}
                                            trimOnBlur
                                        />
                                    )}
                                />
                            </div>

                            <div className="form__group">
                                <Controller
                                    name="url"
                                    control={control}
                                    rules={{ validate: { validateRequiredValue, validatePath } }}
                                    render={({ field, fieldState }) => (
                                        <Input
                                            {...field}
                                            type="text"
                                            data-testid="filters_url"
                                            placeholder={t('enter_url_or_path_hint')}
                                            error={fieldState.error?.message}
                                            trimOnBlur
                                        />
                                    )}
                                />
                            </div>

                            <div className="form__description">
                                {whitelist ? t('enter_valid_allowlist') : t('enter_valid_blocklist')}
                            </div>
                        </>
                    )}

                    {showBulkFilterFields && (
                        <div className="form__group">
                            <Controller
                                name="bulkUrls"
                                control={control}
                                rules={{ validate: { validateRequiredValue, validateBulkFilterUrls } }}
                                render={({ field, fieldState }) => (
                                    <Textarea
                                        {...field}
                                        rows={8}
                                        data-testid="filters_bulk_urls"
                                        placeholder={t(bulkPlaceholderKey)}
                                        error={fieldState.error?.message}
                                        trimOnBlur
                                    />
                                )}
                            />

                            <div className="form__description">{t(bulkHintKey)}</div>
                        </div>
                    )}
                </div>

                <div className="modal-footer">
                    <button type="button" className="btn btn-secondary" onClick={closeModal}>
                        {t('cancel_btn')}
                    </button>

                    {modalType !== MODAL_TYPE.SELECT_MODAL_TYPE && (
                        <button
                            type="submit"
                            data-testid="filters_save"
                            className="btn btn-success"
                            disabled={processingAddFilter || processingConfigFilter}>
                            {t('save_btn')}
                        </button>
                    )}
                </div>
            </form>
        </FormProvider>
    );
};
