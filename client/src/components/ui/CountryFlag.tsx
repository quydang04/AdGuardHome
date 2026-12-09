import React from 'react';

interface CountryFlagProps {
    code?: string;
    className?: string;
}

const renderFlagGraphic = (cc: string): React.ReactNode => {
    switch (cc) {
        case 'VN':
            return (
                <>
                    <rect width="24" height="18" fill="#DA251D" />
                    <polygon
                        points="12,4 13.4,8.3 18,8.3 14.3,10.9 15.7,15.2 12,12.6 8.3,15.2 9.7,10.9 6,8.3 10.6,8.3"
                        fill="#FFCD00"
                    />
                </>
            );
        case 'JP':
            return (
                <>
                    <rect width="24" height="18" fill="#FFFFFF" />
                    <circle cx="12" cy="9" r="4.6" fill="#BC002D" />
                </>
            );
        case 'US':
            return (
                <>
                    <rect width="24" height="18" fill="#B22234" />
                    <rect y="2" width="24" height="2" fill="#FFFFFF" />
                    <rect y="6" width="24" height="2" fill="#FFFFFF" />
                    <rect y="10" width="24" height="2" fill="#FFFFFF" />
                    <rect y="14" width="24" height="2" fill="#FFFFFF" />
                    <rect width="11" height="10" fill="#3C3B6E" />
                    <circle cx="3" cy="3" r="0.8" fill="#FFFFFF" />
                    <circle cx="6" cy="3" r="0.8" fill="#FFFFFF" />
                    <circle cx="9" cy="3" r="0.8" fill="#FFFFFF" />
                    <circle cx="4.5" cy="5.2" r="0.8" fill="#FFFFFF" />
                    <circle cx="7.5" cy="5.2" r="0.8" fill="#FFFFFF" />
                    <circle cx="3" cy="7.4" r="0.8" fill="#FFFFFF" />
                    <circle cx="6" cy="7.4" r="0.8" fill="#FFFFFF" />
                    <circle cx="9" cy="7.4" r="0.8" fill="#FFFFFF" />
                </>
            );
        case 'SG':
            return (
                <>
                    <rect width="24" height="9" fill="#EF3340" />
                    <rect y="9" width="24" height="9" fill="#FFFFFF" />
                    <circle cx="6.2" cy="4.5" r="2.7" fill="#FFFFFF" />
                    <circle cx="7.2" cy="4.5" r="2.3" fill="#EF3340" />
                    <circle cx="8.6" cy="3.1" r="0.55" fill="#FFFFFF" />
                    <circle cx="10.2" cy="4.2" r="0.55" fill="#FFFFFF" />
                    <circle cx="9.6" cy="5.9" r="0.55" fill="#FFFFFF" />
                    <circle cx="7.7" cy="5.9" r="0.55" fill="#FFFFFF" />
                    <circle cx="7.2" cy="4.2" r="0.55" fill="#FFFFFF" />
                </>
            );
        case 'KR':
            return (
                <>
                    <rect width="24" height="18" fill="#FFFFFF" />
                    <circle cx="12" cy="9" r="4.2" fill="#CD2E3A" />
                    <path d="M12,9 a2.1,2.1 0 0,1 -4.2,0 a4.2,4.2 0 0,0 8.4,0 a2.1,2.1 0 0,1 -4.2,0 Z" fill="#0047A0" />
                </>
            );
        case 'CN':
            return (
                <>
                    <rect width="24" height="18" fill="#DE2910" />
                    <polygon points="5,2.5 5.8,4.9 8.3,4.9 6.3,6.3 7.1,8.7 5,7.2 2.9,8.7 3.7,6.3 1.7,4.9 4.2,4.9" fill="#FFDE00" />
                </>
            );
        case 'TW':
            return (
                <>
                    <rect width="24" height="18" fill="#FE0000" />
                    <rect width="12" height="9" fill="#000095" />
                    <circle cx="6" cy="4.5" r="2.3" fill="#FFFFFF" />
                </>
            );
        case 'HK':
            return (
                <>
                    <rect width="24" height="18" fill="#DE2910" />
                    <circle cx="12" cy="9" r="3.4" fill="#FFFFFF" />
                </>
            );
        case 'GB':
            return (
                <>
                    <rect width="24" height="18" fill="#012169" />
                    <path d="M0,0 L24,18 M24,0 L0,18" stroke="#FFFFFF" strokeWidth="3.2" />
                    <path d="M0,0 L24,18 M24,0 L0,18" stroke="#C8102E" strokeWidth="1.4" />
                    <path d="M12,0 V18 M0,9 H24" stroke="#FFFFFF" strokeWidth="5" />
                    <path d="M12,0 V18 M0,9 H24" stroke="#C8102E" strokeWidth="3" />
                </>
            );
        case 'DE':
            return (
                <>
                    <rect width="24" height="6" fill="#111111" />
                    <rect y="6" width="24" height="6" fill="#DD0000" />
                    <rect y="12" width="24" height="6" fill="#FFCE00" />
                </>
            );
        case 'FR':
            return (
                <>
                    <rect width="8" height="18" fill="#0055A4" />
                    <rect x="8" width="8" height="18" fill="#FFFFFF" />
                    <rect x="16" width="8" height="18" fill="#EF4135" />
                </>
            );
        case 'NL':
            return (
                <>
                    <rect width="24" height="6" fill="#AE1C28" />
                    <rect y="6" width="24" height="6" fill="#FFFFFF" />
                    <rect y="12" width="24" height="6" fill="#21468B" />
                </>
            );
        case 'IT':
            return (
                <>
                    <rect width="8" height="18" fill="#009246" />
                    <rect x="8" width="8" height="18" fill="#FFFFFF" />
                    <rect x="16" width="8" height="18" fill="#CE2B37" />
                </>
            );
        case 'ES':
            return (
                <>
                    <rect width="24" height="4.5" fill="#AA151B" />
                    <rect y="4.5" width="24" height="9" fill="#F1BF00" />
                    <rect y="13.5" width="24" height="4.5" fill="#AA151B" />
                </>
            );
        case 'CA':
            return (
                <>
                    <rect width="6" height="18" fill="#FF0000" />
                    <rect x="6" width="12" height="18" fill="#FFFFFF" />
                    <rect x="18" width="6" height="18" fill="#FF0000" />
                    <polygon points="12,4.2 13.5,8 16,7.5 14.2,10.5 15,12 12.6,11.6 12.6,14 11.4,14 11.4,11.6 9,12 9.8,10.5 8,7.5 10.5,8" fill="#FF0000" />
                </>
            );
        case 'AU':
        case 'NZ':
            return (
                <>
                    <rect width="24" height="18" fill="#012169" />
                    <rect width="11" height="9" fill="#012169" />
                    <path d="M5.5,0 V9 M0,4.5 H11" stroke="#FFFFFF" strokeWidth="2.4" />
                    <path d="M5.5,0 V9 M0,4.5 H11" stroke="#C8102E" strokeWidth="1.2" />
                    <circle cx="17" cy="5.5" r="1" fill="#FFFFFF" />
                    <circle cx="19.5" cy="9" r="1" fill="#FFFFFF" />
                    <circle cx="15" cy="11.5" r="1" fill="#FFFFFF" />
                    <circle cx="17.5" cy="14" r="1" fill="#FFFFFF" />
                </>
            );
        case 'TH':
            return (
                <>
                    <rect width="24" height="3" fill="#A51931" />
                    <rect y="3" width="24" height="3" fill="#F4F5F8" />
                    <rect y="6" width="24" height="6" fill="#2D2A4A" />
                    <rect y="12" width="24" height="3" fill="#F4F5F8" />
                    <rect y="15" width="24" height="3" fill="#A51931" />
                </>
            );
        case 'ID':
        case 'PL':
            return (
                <>
                    <rect width="24" height="9" fill={cc === 'ID' ? '#FF0000' : '#FFFFFF'} />
                    <rect y="9" width="24" height="9" fill={cc === 'ID' ? '#FFFFFF' : '#DC143C'} />
                </>
            );
        case 'MY':
            return (
                <>
                    <rect width="24" height="18" fill="#CC0001" />
                    <rect y="3" width="24" height="2.5" fill="#FFFFFF" />
                    <rect y="8" width="24" height="2.5" fill="#FFFFFF" />
                    <rect y="13" width="24" height="2.5" fill="#FFFFFF" />
                    <rect width="12" height="10" fill="#010066" />
                    <circle cx="5.5" cy="5" r="2.6" fill="#FFCC00" />
                    <circle cx="6.5" cy="5" r="2.2" fill="#010066" />
                </>
            );
        case 'PH':
            return (
                <>
                    <rect width="24" height="9" fill="#0038A8" />
                    <rect y="9" width="24" height="9" fill="#CE1126" />
                    <polygon points="0,0 11,9 0,18" fill="#FFFFFF" />
                    <circle cx="4" cy="9" r="2" fill="#FCD116" />
                </>
            );
        case 'IN':
            return (
                <>
                    <rect width="24" height="6" fill="#FF9933" />
                    <rect y="6" width="24" height="6" fill="#FFFFFF" />
                    <rect y="12" width="24" height="6" fill="#138808" />
                    <circle cx="12" cy="9" r="2" fill="none" stroke="#000080" strokeWidth="1" />
                </>
            );
        case 'RU':
            return (
                <>
                    <rect width="24" height="6" fill="#FFFFFF" />
                    <rect y="6" width="24" height="6" fill="#0039A6" />
                    <rect y="12" width="24" height="6" fill="#D52B1E" />
                </>
            );
        case 'UA':
            return (
                <>
                    <rect width="24" height="9" fill="#0057B7" />
                    <rect y="9" width="24" height="9" fill="#FFD700" />
                </>
            );
        case 'CH':
            return (
                <>
                    <rect width="24" height="18" fill="#DA291C" />
                    <rect x="10.2" y="4" width="3.6" height="10" fill="#FFFFFF" />
                    <rect x="7" y="7.2" width="10" height="3.6" fill="#FFFFFF" />
                </>
            );
        case 'SE':
            return (
                <>
                    <rect width="24" height="18" fill="#006AA7" />
                    <rect x="7" width="3.5" height="18" fill="#FECC00" />
                    <rect y="7.25" width="24" height="3.5" fill="#FECC00" />
                </>
            );
        case 'FI':
            return (
                <>
                    <rect width="24" height="18" fill="#FFFFFF" />
                    <rect x="7" width="3.5" height="18" fill="#003580" />
                    <rect y="7.25" width="24" height="3.5" fill="#003580" />
                </>
            );
        case 'NO':
            return (
                <>
                    <rect width="24" height="18" fill="#BA0C2F" />
                    <rect x="6.5" width="4.5" height="18" fill="#FFFFFF" />
                    <rect y="6.75" width="24" height="4.5" fill="#FFFFFF" />
                    <rect x="7.5" width="2.5" height="18" fill="#00205B" />
                    <rect y="7.75" width="24" height="2.5" fill="#00205B" />
                </>
            );
        case 'DK':
            return (
                <>
                    <rect width="24" height="18" fill="#C60C30" />
                    <rect x="7" width="3" height="18" fill="#FFFFFF" />
                    <rect y="7.5" width="24" height="3" fill="#FFFFFF" />
                </>
            );
        case 'BR':
            return (
                <>
                    <rect width="24" height="18" fill="#009B3A" />
                    <polygon points="12,2.5 21,9 12,15.5 3,9" fill="#FEDF00" />
                    <circle cx="12" cy="9" r="3.2" fill="#002776" />
                </>
            );
        case 'TR':
            return (
                <>
                    <rect width="24" height="18" fill="#E30A17" />
                    <circle cx="9.5" cy="9" r="3.8" fill="#FFFFFF" />
                    <circle cx="10.7" cy="9" r="3.1" fill="#E30A17" />
                    <circle cx="14" cy="9" r="1.1" fill="#FFFFFF" />
                </>
            );
        case 'AE':
            return (
                <>
                    <rect x="6" width="18" height="6" fill="#00732F" />
                    <rect x="6" y="6" width="18" height="6" fill="#FFFFFF" />
                    <rect x="6" y="12" width="18" height="6" fill="#111111" />
                    <rect width="6" height="18" fill="#FF0000" />
                </>
            );
        case 'BE':
            return (
                <>
                    <rect width="8" height="18" fill="#111111" />
                    <rect x="8" width="8" height="18" fill="#FAE042" />
                    <rect x="16" width="8" height="18" fill="#ED2939" />
                </>
            );
        case 'AT':
            return (
                <>
                    <rect width="24" height="6" fill="#ED2939" />
                    <rect y="6" width="24" height="6" fill="#FFFFFF" />
                    <rect y="12" width="24" height="6" fill="#ED2939" />
                </>
            );
        case 'IE':
            return (
                <>
                    <rect width="8" height="18" fill="#169B62" />
                    <rect x="8" width="8" height="18" fill="#FFFFFF" />
                    <rect x="16" width="8" height="18" fill="#FF883E" />
                </>
            );
        case 'PT':
            return (
                <>
                    <rect width="9" height="18" fill="#006600" />
                    <rect x="9" width="15" height="18" fill="#FF0000" />
                    <circle cx="9" cy="9" r="3" fill="#FFCC00" />
                </>
            );
        default:
            return null;
    }
};

export const CountryFlag = ({ code, className }: CountryFlagProps) => {
    const cc = String(code || '').trim().toUpperCase();
    if (!cc) {
        return null;
    }

    const graphic = renderFlagGraphic(cc);
    if (!graphic) {
        return <span className={`geo-cc-pill ${className || ''}`}>{cc}</span>;
    }

    return (
        <svg
            className={`country-flag ${className || ''}`}
            viewBox="0 0 24 18"
            width="16"
            height="12"
            role="img"
            aria-label={cc}>
            {graphic}
        </svg>
    );
};

export default CountryFlag;
