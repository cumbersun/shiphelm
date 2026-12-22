import { useId } from 'react';

export function AgentAnalysisIcon({ size = 16 }: { size?: number }) {
    const gradientId = `agent-analysis-${useId().replace(/:/g, '')}`;
    return <svg width={size} height={size} viewBox="0 0 16 16" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true" className="shrink-0">
        <path fillRule="evenodd" clipRule="evenodd" d="M10.5632 12.6882H8.61003L7.89453 10.7493H3.90625L3.19076 12.6882H1.33398L4.85482 3.33594H7.04167L10.5632 12.6882ZM5.625 6.11393L4.44271 9.31836H7.35807L6.17513 6.11393L5.90039 5.15104L5.625 6.11393Z" fill={`url(#${gradientId})`} />
        <path d="M13.3047 12.6855H11.5436V7.8724H13.3047V12.6855Z" fill={`url(#${gradientId})`} />
        <path d="M12.3568 2.66602C12.5592 2.66623 12.7377 2.79579 12.8014 2.98568L13.196 4.16081L14.3802 4.55273C14.763 4.67944 14.763 5.3095 14.3802 5.4362L13.196 5.82812L12.8014 7.00326C12.7377 7.19315 12.5592 7.3214 12.3568 7.32161C12.1541 7.32161 11.9746 7.192 11.9108 7.00195L11.5169 5.82682L10.332 5.4349C10.142 5.37279 10.0118 5.19397 10.0117 4.99414C10.0117 4.79418 10.1407 4.61611 10.332 4.55273L11.5169 4.16081L11.9108 2.98568C11.9746 2.79563 12.1541 2.66602 12.3568 2.66602Z" fill={`url(#${gradientId})`} />
        <defs>
            <linearGradient id={gradientId} x1="3.8694" y1="11.2252" x2="10.4374" y2="4.04713" gradientUnits="userSpaceOnUse">
                <stop stopColor="#0068FF" />
                <stop offset="0.466346" stopColor="#7A3FFB" />
                <stop offset="1" stopColor="#FE8557" />
            </linearGradient>
        </defs>
    </svg>;
}
