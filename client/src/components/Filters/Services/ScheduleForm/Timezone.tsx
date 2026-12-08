import React, { useMemo } from 'react';
import ct from 'countries-and-timezones';
import { useTranslation } from 'react-i18next';

import CustomDropdownSelect from '../../../ui/CustomDropdownSelect';
import { LOCAL_TIMEZONE_VALUE } from '../../../../helpers/constants';

interface TimezoneProps {
    timezone: string;
    setTimezone: (zone: string) => void;
    compact?: boolean;
}

export const Timezone = ({ timezone, setTimezone, compact = false }: TimezoneProps) => {
    const [t] = useTranslation();

    const options = useMemo(() => {
        const allZones = ct.getAllTimezones();
        const zoneEntries = Object.keys(allZones)
            .filter((zone) => zone !== 'UTC' && zone !== LOCAL_TIMEZONE_VALUE)
            .sort((a, b) => a.localeCompare(b))
            .map((zone) => ({
                value: zone,
                label: `${zone} (GMT${allZones[zone].utcOffsetStr})`,
            }));

        return [
            { value: LOCAL_TIMEZONE_VALUE, label: t('schedule_timezone_local', 'System local timezone (Local)') },
            { value: 'UTC', label: 'UTC (GMT+00:00)' },
            ...zoneEntries,
        ];
    }, [t]);

    return (
        <div className={compact ? 'schedule__timezone schedule__timezone--inline' : 'schedule__timezone'}>
            <label className="form__label form__label--with-desc mb-2">{t('schedule_timezone')}</label>

            <CustomDropdownSelect<string>
                value={timezone || LOCAL_TIMEZONE_VALUE}
                options={options}
                onChange={(val) => setTimezone(val)}
            />
        </div>
    );
};
