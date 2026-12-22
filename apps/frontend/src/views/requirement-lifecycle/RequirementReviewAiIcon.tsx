import { useId } from 'react';

/** Figma icon_ai_tab：审查流程节点与信息审查表单共用。 */
export function RequirementReviewAiIcon() {
    const gradientId = `review-ai-${useId().replace(/:/g, '')}`;
    return (
        <svg
            className="h-[10px] w-[14px] shrink-0"
            viewBox="0 0 13.3333 10.0221"
            fill="none"
            aria-hidden
        >
            <path
                fillRule="evenodd"
                clipRule="evenodd"
                d="M9.22917 10.0221H7.27604L6.56055 8.08333H2.57227L1.85677 10.0221H0L3.52083 0.669922H5.70768L9.22917 10.0221ZM4.29102 3.44792L3.10872 6.65234H6.02409L4.84115 3.44792L4.56641 2.48503L4.29102 3.44792Z"
                fill={`url(#${gradientId})`}
            />
            <path d="M11.9707 10.0195H10.2096V5.20638H11.9707V10.0195Z" fill={`url(#${gradientId})`} />
            <path
                d="M11.0228 0C11.2252 0.000214246 11.4037 0.129772 11.4674 0.319661L11.862 1.49479L13.0462 1.88672C13.429 2.01343 13.429 2.64349 13.0462 2.77018L11.862 3.16211L11.4674 4.33724C11.4037 4.52713 11.2252 4.65539 11.0228 4.6556C10.8201 4.6556 10.6406 4.52599 10.5768 4.33594L10.1829 3.16081L8.99805 2.76888C8.80805 2.70677 8.67786 2.52796 8.67773 2.32813C8.67773 2.12817 8.80669 1.95009 8.99805 1.88672L10.1829 1.49479L10.5768 0.319661C10.6406 0.129614 10.8201 -8.85853e-09 11.0228 0Z"
                fill={`url(#${gradientId})`}
            />
            <defs>
                <linearGradient id={gradientId} x1="2.53542" y1="8.55923" x2="9.10342" y2="1.38112" gradientUnits="userSpaceOnUse">
                    <stop stopColor="#0068FF" />
                    <stop offset="0.466346" stopColor="#7A3FFB" />
                    <stop offset="1" stopColor="#FE8557" />
                </linearGradient>
            </defs>
        </svg>
    );
}
