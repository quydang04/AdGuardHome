import React from 'react';
import { useTranslation } from 'react-i18next';

import { formatNumber } from '../../helpers/helpers';

type SummaryProps = {
    label: string;
    hint: string;
    total: number;
    activeCount?: number;
    listsCount?: number;
};

const Summary = ({ label, hint, total, activeCount, listsCount }: SummaryProps) => {
    const { t } = useTranslation();

    return (
        <div className="filters-summary">
            <div className="filters-summary__info">
                <div className="filters-summary__title-row">
                    <span className="filters-summary__label">{label}</span>
                    {typeof activeCount === 'number' && typeof listsCount === 'number' && (
                        <span className="filters-summary__lists-pill">
                            {t('filters_summary_active_lists', '{{active}} / {{total}} lists active', {
                                active: activeCount,
                                total: listsCount,
                            })}
                        </span>
                    )}
                </div>
                <div className="filters-summary__hint">{hint}</div>
            </div>

            <div className="filters-summary__metric">
                <span className="filters-summary__count">{formatNumber(total)}</span>
                <span className="filters-summary__unit">{t('filters_summary_rules_unit', 'rules')}</span>
            </div>
        </div>
    );
};

export default Summary;
