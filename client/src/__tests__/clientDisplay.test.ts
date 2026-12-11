import { describe, expect, test } from 'vitest';

import { getClientDisplayName } from '../helpers/renderFormattedClientCell';
import { getClientSubtitleText } from '../components/Dashboard/MobileStatsList';

describe('client display helpers', () => {
    test('getClientDisplayName prioritizes hostname, then vendor + model without duplication, then Private MAC', () => {
        expect(
            getClientDisplayName({
                name: 'iPhone của Quý',
                vendor: 'Apple',
                model: 'iPhone 15 Pro Max',
                randomized_mac: true,
            }),
        ).toBe('iPhone của Quý');

        expect(
            getClientDisplayName({
                name: '',
                vendor: 'Apple',
                model: 'iPhone 15 Pro Max',
                randomized_mac: true,
            }),
        ).toBe('Apple iPhone 15 Pro Max');

        expect(
            getClientDisplayName({
                name: '',
                vendor: 'Apple',
                model: 'Apple TV',
            }),
        ).toBe('Apple TV');

        expect(
            getClientDisplayName({
                name: '',
                vendor: 'Samsung',
                model: '',
            }),
        ).toBe('Samsung');

        expect(
            getClientDisplayName({
                name: '',
                vendor: '',
                randomized_mac: true,
            }),
        ).toBe('Private MAC');

        expect(getClientDisplayName(null)).toBe('');
    });

    test('getClientSubtitleText formats device name, vendor, model, MAC, and WHOIS cleanly', () => {
        expect(
            getClientSubtitleText({
                name: 'MacBook-Pro',
                vendor: 'Apple',
                model: 'MacBook Pro',
                mac: '3c:15:c2:11:22:33',
            }),
        ).toBe('MacBook-Pro · Apple · MacBook Pro');

        expect(
            getClientSubtitleText({
                name: '',
                vendor: '',
                randomized_mac: true,
                mac: 'da:a1:19:01:02:03',
            }),
        ).toBe('Private MAC · da:a1:19:01:02:03');

        expect(
            getClientSubtitleText({
                name: '',
                whois_info: {
                    country: 'Vietnam',
                    orgname: 'VNPT Corp',
                },
            }),
        ).toBe('Vietnam · VNPT Corp');
    });
});
