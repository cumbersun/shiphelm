import { useEffect, type ReactNode } from 'react';
import { setDocumentTitle } from '../utils/documentTitle';
import { CalendarDays, UsersRound } from 'lucide-react';
import { IconBoxMultiple, IconSettingsCog, IconAffiliate, IconSquares, IconStack2, IconLayoutGrid, IconLicense, IconRobotFace, IconSitemap, IconBulb, IconChartBar, IconClipboardCheck, IconClipboardData, IconDatabaseSearch, IconSmartHome, IconListDetails, IconMcp, IconMessageReply, IconTestPipe } from '@/ui/icons';
import i18n from '@/i18n';
import { canAccessResourcePool } from './admin/resourcePoolAccess';
export interface SidebarNavItem {
    key: string;
    label: string;
    collapsedLabel?: string;
    icon: ReactNode;
    href?: string;
    external?: boolean;
    hidden?: boolean;
    requiresAdmin?: boolean;
    requiresSystemManagementAccess?: boolean;
    requiresRoleManagementAccess?: boolean;
    requiresResourcePoolAccess?: boolean;
    requiresReleaseDashboardAccess?: boolean;
    requiresTestCaseAccess?: boolean;
    children?: SidebarNavItem[];
}

const iconWrap = (svg: ReactNode): ReactNode => (
    <span aria-hidden="true" className="inline-flex items-center justify-center" style={{ width: 24, height: 24 }}>
        {svg}
    </span>
);

const strokeSvgProps = {
    viewBox: '0 0 24 24',
    fill: 'none',
    xmlns: 'http://www.w3.org/2000/svg',
    width: '1em',
    height: '1em',
    stroke: 'currentColor',
    strokeWidth: 2,
    strokeLinecap: 'round' as const,
    strokeLinejoin: 'round' as const,
    focusable: false as const,
};

/** 管理中心齿轮图标，主菜单项与 AdminCenterNav 共用 */
const adminCenterIcon: ReactNode = (
    <span aria-hidden="true" className="inline-flex h-4 w-4 items-center justify-center">
        <svg viewBox="0 0 20 20" fill="none" xmlns="http://www.w3.org/2000/svg" width="1em" height="1em" focusable="false">
            <path opacity="0.25" fillRule="evenodd" clipRule="evenodd" d="M8.7 1.7a1.4 1.4 0 0 1 2.6 0l.3.9a1.4 1.4 0 0 0 2 .83l.85-.43a1.4 1.4 0 0 1 1.84 1.84l-.43.85a1.4 1.4 0 0 0 .83 2l.9.3a1.4 1.4 0 0 1 0 2.62l-.9.3a1.4 1.4 0 0 0-.83 2l.43.85a1.4 1.4 0 0 1-1.84 1.84l-.85-.43a1.4 1.4 0 0 0-2 .83l-.3.9a1.4 1.4 0 0 1-2.6 0l-.3-.9a1.4 1.4 0 0 0-2-.83l-.85.43a1.4 1.4 0 0 1-1.84-1.84l.43-.85a1.4 1.4 0 0 0-.83-2l-.9-.3a1.4 1.4 0 0 1 0-2.62l.9-.3a1.4 1.4 0 0 0 .83-2l-.43-.85A1.4 1.4 0 0 1 4.55 3l.85.43a1.4 1.4 0 0 0 2-.83l.3-.9ZM10 12.5a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5Z" fill="currentColor" />
        </svg>
    </span>
);

export interface SidebarSection {
    title: string;
    requiresAdmin?: boolean;
    items: SidebarNavItem[];
}

export interface AdminCenterNav {
    key: string;
    label: string;
    collapsedLabel?: string;
    icon: ReactNode;
    items: SidebarNavItem[];
}

export interface SidebarVisibilityOptions {
    showProjectSpaceConfig?: boolean;
    showSystemManagement?: boolean;
    showRoleManagement?: boolean;
    showResourcePool?: boolean;
    showReleaseDashboard?: boolean;
    /** 用例管理能力位：capabilities 接口 testCaseAccess.enabled；缺失/false 整个入口隐藏 */
    showTestCaseManagement?: boolean;
}

export const REQUIREMENT_MANAGEMENT_MENU_KEY = '/project-space/requirements-v2';
export const TASK_MANAGEMENT_MENU_KEY = '/project-space/tasks';
export const RESOURCE_CALENDAR_MENU_KEY = '/project-space/resource-calendar';
export const VIEW_MANAGEMENT_MENU_KEY = '/project-space/view-management';

/* ── 图标 ── 顶层分组/入口图标对齐二期 HTML（viewBox 16、stroke 1.5）；叶子项展开态仅显示圆点。 */

const strokeSvg16Props = {
    viewBox: '0 0 16 16',
    fill: 'none',
    xmlns: 'http://www.w3.org/2000/svg',
    width: '1em',
    height: '1em',
    stroke: 'currentColor',
    strokeWidth: 1.5,
    strokeLinecap: 'round' as const,
    strokeLinejoin: 'round' as const,
    focusable: false as const,
};

const iconWorkbench: ReactNode = iconWrap(
    <IconSmartHome size={20} stroke={1.8} />,
);

// Figma 221:12307：空间 / icon_automated
const iconSpace: ReactNode = iconWrap(
    <svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" width="1em" height="1em" focusable="false">
        <path d="M6.47093 3.07625C7.38249 3.05919 8.38863 3.28592 9.41429 3.68562C10.2469 4.01011 11.119 4.46034 12.0022 5.01863C12.8795 4.46588 13.7461 4.02092 14.5735 3.69929C15.5977 3.30121 16.6032 3.07469 17.5139 3.09285C18.4304 3.11127 19.3087 3.38128 19.9631 4.03523C20.6176 4.68966 20.888 5.56866 20.9065 6.48543C20.9247 7.39618 20.6991 8.40155 20.301 9.42586C19.9796 10.2529 19.5331 11.1183 18.9807 11.9952C19.5399 12.8794 19.9908 13.7525 20.3157 14.586C20.7155 15.6118 20.9421 16.6187 20.925 17.5303C20.9078 18.4479 20.6385 19.3275 19.9836 19.9825C19.3286 20.6374 18.449 20.9066 17.5315 20.9239C16.6198 20.941 15.613 20.7143 14.5871 20.3145C13.7539 19.9898 12.8812 19.5394 11.9973 18.9805C11.1196 19.5336 10.2527 19.9792 9.42503 20.3009C8.40077 20.6989 7.39631 20.9245 6.48558 20.9063C5.56865 20.888 4.68993 20.6175 4.03539 19.963C3.38132 19.3085 3.11134 18.4304 3.093 17.5137C3.07485 16.6031 3.3004 15.5985 3.69847 14.5743C4.02018 13.7466 4.4657 12.8797 5.01878 12.002C4.46045 11.1187 4.01127 10.2458 3.68675 9.41316C3.28706 8.38748 3.05931 7.38136 3.0764 6.4698C3.09368 5.55213 3.36375 4.67171 4.01878 4.01668C4.67378 3.36207 5.55353 3.0935 6.47093 3.07625ZM17.8498 13.6075C17.2591 14.3709 16.5949 15.13 15.8625 15.8624C15.1307 16.5942 14.3724 17.2583 13.6096 17.8487C14.174 18.1694 14.7213 18.4341 15.2414 18.6368C16.1287 18.9826 16.8937 19.1364 17.4973 19.1251C18.0946 19.1139 18.4755 18.9456 18.7112 18.71C18.9466 18.4743 19.115 18.0934 19.1262 17.4962C19.1375 16.8926 18.9837 16.1275 18.6379 15.2403C18.4351 14.7199 18.1707 14.1721 17.8498 13.6075ZM6.15257 13.6124C5.83689 14.1703 5.57718 14.7121 5.37718 15.2266C5.03308 16.112 4.88075 16.876 4.89281 17.4786C4.90482 18.0745 5.07285 18.4543 5.30882 18.6905C5.54505 18.9267 5.92536 19.0956 6.52171 19.1075C7.12435 19.1195 7.8883 18.9672 8.77367 18.6231C9.28787 18.4232 9.82842 18.1622 10.386 17.8468C9.62499 17.2566 8.86834 16.5928 8.13793 15.8624C7.40687 15.1313 6.74313 14.3741 6.15257 13.6124ZM12.0012 7.19148C11.1374 7.8168 10.2609 8.55977 9.41039 9.41023C8.56011 10.2605 7.81685 11.1364 7.19164 12.0001C7.8178 12.8633 8.56129 13.7388 9.41136 14.5889C10.261 15.4386 11.1365 16.1817 11.9993 16.8077C12.8629 16.1825 13.7388 15.4392 14.5891 14.5889C15.4397 13.7383 16.1834 12.8621 16.8088 11.9981C16.1829 11.1355 15.4396 10.2608 14.5901 9.41121C13.74 8.56117 12.8644 7.81764 12.0012 7.19148ZM6.50511 4.87507C5.90822 4.88629 5.52791 5.0548 5.29222 5.29011C5.05662 5.52571 4.88748 5.90672 4.87621 6.50398C4.86498 7.10747 5.01788 7.87291 5.36351 8.75984C5.56594 9.27924 5.82955 9.82619 6.14964 10.3897C6.74015 9.62677 7.40595 8.86974 8.13793 8.13777C8.86994 7.40578 9.62693 6.73993 10.3899 6.14949C9.8266 5.82955 9.28016 5.56573 8.76097 5.36336C7.87405 5.01772 7.1086 4.86385 6.50511 4.87507ZM17.4787 4.89265C16.8763 4.8806 16.1119 5.03214 15.2268 5.37605C14.7126 5.57589 14.171 5.83604 13.6135 6.15144C14.3753 6.74208 15.1323 7.4066 15.8635 8.13777C16.5935 8.86777 17.257 9.62332 17.8469 10.3839C18.162 9.82683 18.4236 9.28726 18.6233 8.77351C18.9673 7.88831 19.1197 7.12411 19.1077 6.52156C19.0956 5.92552 18.9267 5.54482 18.6907 5.30867C18.4545 5.07276 18.0744 4.90475 17.4787 4.89265Z" fill="currentColor" />
    </svg>,
);

const iconSpaceGroup: ReactNode = iconWrap(
    <IconBoxMultiple size={20} stroke={1.8} aria-hidden />,
);

const iconSystem: ReactNode = iconWrap(
    <IconSettingsCog size={20} stroke={1.8} aria-hidden />,
);

const iconRequirements: ReactNode = iconWrap(
    <svg {...strokeSvgProps}>
        <g opacity="0.6">
            <path d="M9 5H7a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V7a2 2 0 0 0-2-2h-2" />
            <rect x="9" y="3" width="6" height="4" rx="1" />
            <path d="M9 12h6M9 16h4" />
        </g>
    </svg>,
);

const iconBugs: ReactNode = iconWrap(
    <svg viewBox="0 0 16 16" fill="none" xmlns="http://www.w3.org/2000/svg" width="1em" height="1em" focusable="false">
        <path fillRule="evenodd" clipRule="evenodd" d="M2.93717 4.56274C2.95265 4.73287 3.02699 4.89279 3.14876 5.01457C3.28629 5.15209 3.4725 5.22941 3.66699 5.22941H12.3337C12.5282 5.22941 12.7144 5.15209 12.8519 5.01457C12.9737 4.89279 13.048 4.73287 13.0635 4.56274H14.264C14.2472 5.05136 14.0477 5.51665 13.7008 5.86353C13.3383 6.2261 12.8464 6.42993 12.3337 6.42993H12.2673V8.22941H14.2673V9.42993H12.2673V10.163C12.2673 10.4224 12.2438 10.676 12.1995 10.9221L12.1891 10.982L12.2471 10.9983C12.8282 11.1615 13.3401 11.5101 13.7048 11.9911C14.0694 12.4722 14.2672 13.0594 14.2673 13.663V13.7633H13.0667V13.663L13.0615 13.5302C13.0352 13.2216 12.9179 12.9265 12.723 12.6832C12.5002 12.4052 12.1891 12.2114 11.8415 12.1337L11.792 12.1226L11.7679 12.1676C11.4043 12.8509 10.8619 13.4227 10.1982 13.8212C9.5345 14.2197 8.77453 14.4302 8.00033 14.4299C7.22612 14.4302 6.46615 14.2197 5.80241 13.8212C5.1388 13.4227 4.59636 12.8509 4.23275 12.1676L4.20866 12.1226L4.15918 12.1337C3.81151 12.2114 3.50043 12.4052 3.27767 12.6832C3.05497 12.9612 2.93397 13.3068 2.93392 13.663V13.7633H1.7334V13.663C1.7334 12.3937 2.5886 11.3244 3.75358 10.9983L3.81152 10.982L3.80111 10.9221C3.75623 10.6716 3.73328 10.4175 3.7334 10.163V9.42993H1.7334V8.22941H3.7334V6.42993H3.66699C3.15424 6.42993 2.66238 6.2261 2.2998 5.86353C1.95293 5.51665 1.75345 5.05136 1.73665 4.56274H2.93717ZM4.93392 6.42993V10.163L4.93652 10.2932C4.96409 10.9419 5.19699 11.5664 5.60319 12.0758C6.03648 12.619 6.64125 12.9993 7.31869 13.1539L7.40007 13.1721V7.56274H8.60059V13.1721L8.68197 13.1539C10.0476 12.8438 11.0667 11.6224 11.0667 10.163V6.42993H4.93392Z" fill="currentColor" />
        <path d="M8.00033 1.56274C8.77829 1.56274 9.52444 1.87201 10.0745 2.42212C10.609 2.95655 10.9149 3.67603 10.932 4.42993H9.73014C9.71344 3.99438 9.53559 3.57978 9.22624 3.27043C8.90117 2.94536 8.46003 2.76327 8.00033 2.76327C7.54062 2.76327 7.09948 2.94536 6.77441 3.27043C6.46506 3.57978 6.28721 3.99438 6.27051 4.42993H5.06868C5.08574 3.67603 5.39168 2.95655 5.92611 2.42212C6.47621 1.87201 7.22236 1.56274 8.00033 1.56274Z" fill="currentColor" />
    </svg>,
);

// 用例管理：清单 + 对勾（复用 stroke 24 图标模式，与需求/任务的剪贴板族一致）
// 用例管理：Tabler test-pipe（试管），与任务管理的 clipboard-check、需求管理的剪贴板区分开。
const iconTestCases: ReactNode = iconWrap(<IconTestPipe size={16} stroke={1.8} />);

const iconSprints: ReactNode = iconWrap(
    <svg {...strokeSvgProps}>
        <g opacity="0.6">
            <path d="M4 6h16" />
            <path d="M8 2v4" />
            <path d="M16 2v4" />
            <rect x="3" y="4" width="18" height="17" rx="2" />
            <path d="M8 11h8" />
            <path d="M8 15h5" />
        </g>
    </svg>,
);

const iconViewManagement: ReactNode = iconWrap(
    <IconLayoutGrid size={16} stroke={1.8} aria-hidden />,
);

// 设计提供的「work」图标（assets/release-dashboard/icon-work.svg）内联为 currentColor，才能随主题变色并命中侧栏选中态渐变。
const iconReleaseDashboard: ReactNode = iconWrap(
    <svg viewBox="0 0 20 20" fill="none" xmlns="http://www.w3.org/2000/svg" width="1em" height="1em" focusable="false" data-release-dashboard-nav-icon>
        <path d="M9.9935 1.89618C12.3637 1.89618 14.2855 3.81795 14.2855 6.18817C14.2854 6.90365 14.1088 7.57749 13.7988 8.16978C13.7307 8.29971 13.5932 8.37648 13.4465 8.37648H12.2013C12.0437 8.37648 11.9653 8.16687 12.0703 8.04934C12.5134 7.55403 12.7848 6.90079 12.7848 6.18817C12.7848 4.64638 11.5353 3.39683 9.9935 3.39683C8.4518 3.39694 7.20216 4.64644 7.20216 6.18817C7.20225 7.07122 7.61212 7.8586 8.25522 8.3716C8.46825 8.54174 8.57257 8.81405 8.52703 9.08287C8.48129 9.35173 8.29288 9.5753 8.03549 9.66555C5.7292 10.4744 4.07716 12.6693 4.07716 15.249V16.9157H2.57651V15.249C2.57651 12.4094 4.17286 9.94477 6.5145 8.69875C6.0043 7.9934 5.70157 7.12629 5.70151 6.18817C5.70151 3.81802 7.62337 1.89629 9.9935 1.89618ZM17.5 10.083C17.9142 10.083 18.2503 10.4191 18.2503 10.8334V15.8334C18.2503 16.2476 17.9142 16.5837 17.5 16.5837H7.61882V15.083H10.4997V10.8334C10.4997 10.4191 10.8358 10.083 11.25 10.083H17.5ZM12.0003 15.083H16.7497V11.5837H12.0003V15.083Z" fill="currentColor" />
    </svg>,
);

const iconTasks: ReactNode = iconWrap(<IconClipboardCheck size={16} stroke={1.8} />);

const iconFeedbacks: ReactNode = iconWrap(<IconMessageReply size={16} stroke={1.8} />);

const iconResourceCalendar: ReactNode = iconWrap(
    <CalendarDays size={16} strokeWidth={1.8} />,
);

const iconSpaceConfig: ReactNode = iconWrap(
    <IconStack2 size={16} stroke={1.8} aria-hidden />,
);

const iconCapability: ReactNode = iconWrap(
    <IconAffiliate size={20} stroke={1.8} aria-hidden />,
);

const iconSkills: ReactNode = iconWrap(
    <IconLicense size={16} stroke={1.8} aria-hidden />,
);

const iconAgentMcp: ReactNode = iconWrap(<IconMcp size={16} stroke={1.8} />);

const iconKnowledge: ReactNode = iconWrap(
    <IconDatabaseSearch size={16} stroke={1.8} />,
);

const iconAgent: ReactNode = iconWrap(
    <IconRobotFace size={16} stroke={1.8} aria-hidden />
);

const iconCreativeTopics: ReactNode = iconWrap(
    <IconListDetails size={16} stroke={1.8} />,
);

const iconCreativeStatistics: ReactNode = iconWrap(
    <IconChartBar size={16} stroke={1.8} />,
);

const iconWorkflow: ReactNode = iconWrap(
    <IconSitemap size={16} stroke={1.8} aria-hidden />,
);

// 数据与度量（柱状图 + 折线，stroke 16）
const iconMetrics: ReactNode = iconWrap(
    <svg {...strokeSvg16Props}>
        <path d="M2 13.5h12" />
        <rect x="3" y="8" width="2.4" height="4" rx="0.5" />
        <rect x="7" y="5.5" width="2.4" height="6.5" rx="0.5" />
        <rect x="11" y="9.5" width="2.4" height="2.5" rx="0.5" />
    </svg>,
);

const iconTaskMetrics: ReactNode = iconWrap(<IconClipboardData size={16} stroke={1.8} />);

const iconAdminSpaces: ReactNode = iconWrap(
    <IconSquares size={16} stroke={1.8} aria-hidden />,
);

// const iconAdminPermissions: ReactNode = iconWrap(
//     <svg viewBox="0 0 20 20" fill="none" xmlns="http://www.w3.org/2000/svg" width="1em" height="1em" focusable="false">
//         <path opacity="0.25" fillRule="evenodd" clipRule="evenodd" d="M2 10 A4 4 0 0 1 10 10 A4 4 0 0 1 2 10Z M4 10 A2 2 0 0 1 8 10 A2 2 0 0 1 4 10Z M10 9H17V11H15.5V12.5H14.5V11H13V13H12V11H10Z" fill="currentColor" />
//     </svg>,
// );

const iconAdminRoles: ReactNode = iconWrap(
    <svg viewBox="0 0 20 20" fill="none" xmlns="http://www.w3.org/2000/svg" width="1em" height="1em" focusable="false">
        <g clipPath="url(#nav-roles-clip)">
            <path opacity="0.25" d="M10.3673 9.16675C13.0805 9.16675 15.4168 11.4304 15.4168 14.2222V16.2499C15.4167 17.1665 14.6667 17.9165 13.75 17.9165H6.23199C5.31532 17.9165 4.58333 17.1665 4.5832 16.2499V14.2227C4.5832 11.4304 6.92729 9.1672 9.64002 9.1672L10.3673 9.16675ZM5.10365 9.99993C5.20865 9.99993 5.31274 10.0045 5.41684 10.0136C3.20411 11.5254 3.06274 12.9327 3.06274 16.4199V16.6667L1.4 16.6665C0.983333 16.6665 0.562744 16.3313 0.562744 15.8332V13.7917C0.562744 11.6977 2.31502 9.99993 4.34956 9.99993H5.10365ZM15.6505 9.99993C17.685 9.99993 19.4373 11.6977 19.4373 13.7917V15.8332C19.4373 16.3191 19.0667 16.6665 18.5667 16.6665L16.9373 16.6667V16.4199C16.9373 12.9327 16.7959 11.5254 14.5832 10.0136C14.6868 10.0045 14.7914 9.99993 14.8968 9.99993H15.6505ZM15.4168 5.41675C15.6631 5.41675 15.9069 5.46525 16.1344 5.55947C16.3619 5.6537 16.5686 5.79181 16.7427 5.96592C16.9168 6.14003 17.0549 6.34673 17.1491 6.57422C17.2433 6.8017 17.2918 7.04552 17.2918 7.29175C17.2918 7.53798 17.2433 7.78179 17.1491 8.00928C17.0549 8.23677 16.9168 8.44346 16.7427 8.61757C16.5686 8.79168 16.3619 8.9298 16.1344 9.02402C15.9069 9.11825 15.6631 9.16675 15.4168 9.16675C14.9196 9.16675 14.4426 8.9692 14.091 8.61757C13.7394 8.26594 13.5418 7.78903 13.5418 7.29175C13.5418 6.79447 13.7394 6.31755 14.091 5.96592C14.4426 5.61429 14.9196 5.41675 15.4168 5.41675ZM4.5832 5.41675C4.82943 5.41675 5.07325 5.46525 5.30073 5.55947C5.52822 5.6537 5.73491 5.79181 5.90902 5.96592C6.08313 6.14003 6.22125 6.34673 6.31547 6.57422C6.4097 6.8017 6.4582 7.04552 6.4582 7.29175C6.4582 7.53798 6.4097 7.78179 6.31547 8.00928C6.22125 8.23677 6.08313 8.44346 5.90902 8.61757C5.73491 8.79168 5.52822 8.9298 5.30073 9.02402C5.07325 9.11825 4.82943 9.16675 4.5832 9.16675C4.08592 9.16675 3.609 8.9692 3.25737 8.61757C2.90574 8.26594 2.7082 7.78903 2.7082 7.29175C2.7082 6.79447 2.90574 6.31755 3.25737 5.96592C3.609 5.61429 4.08592 5.41675 4.5832 5.41675ZM10 1.66675C10.7736 1.66675 11.5155 1.97405 12.0625 2.52106C12.6095 3.06807 12.9168 3.80998 12.9168 4.58357C12.9168 5.35715 12.6095 6.09906 12.0625 6.64607C11.5155 7.19308 10.7736 7.50038 10 7.50038C9.22643 7.50038 8.48452 7.19308 7.93752 6.64607C7.39051 6.09906 7.0832 5.35715 7.0832 4.58357C7.0832 3.80998 7.39051 3.06807 7.93752 2.52106C8.48452 1.97405 9.22643 1.66675 10 1.66675Z" fill="currentColor" />
        </g>
        <defs>
            <clipPath id="nav-roles-clip"><rect width="20" height="20" fill="white" /></clipPath>
        </defs>
    </svg>,
);

const iconResourcePool: ReactNode = iconWrap(
    <UsersRound size={16} strokeWidth={1.8} />,
);

/**
 * 左侧主导航树（v2.1）。顶层为：工作台（叶子）+ 空间 / 系统管理 / 能力中心 三个常驻展开分组。
 * 分组节点（含 children）作为不可点击的分组标题；叶子项 key 即路由。
 * 看板已彻底下线，工作台接管根路由 `/`。
 */
export const sidebarNav: SidebarNavItem[] = [
    { key: '/', label: '工作台', icon: iconWorkbench },
    {
        key: 'group:space',
        label: '空间管理',
        collapsedLabel: '空间',
        icon: iconSpaceGroup,
        children: [
            { key: '/project-space/projects', label: '项目管理', icon: iconSpace },
            { key: REQUIREMENT_MANAGEMENT_MENU_KEY, label: '需求管理', icon: iconRequirements },
            { key: TASK_MANAGEMENT_MENU_KEY, label: '任务管理', icon: iconTasks },
            { key: '/project-space/bugs', label: 'BUG管理', icon: iconBugs },
            { key: '/test-cases', label: i18n.t('caseManagement.nav'), icon: iconTestCases },
            { key: '/project-space/feedbacks', label: '反馈中心', icon: iconFeedbacks },
            { key: RESOURCE_CALENDAR_MENU_KEY, label: '资源日历', icon: iconResourceCalendar },
            { key: '/project-space/sprints', label: '迭代管理', icon: iconSprints },
            { key: VIEW_MANAGEMENT_MENU_KEY, label: '视图管理', icon: iconViewManagement },
            { key: '/project-space/space-management', label: '空间配置', icon: iconSpaceConfig },
        ],
    },
    {
        key: 'group:admin-cockpit',
        label: '管理驾驶舱',
        collapsedLabel: '驾驶舱',
        icon: iconReleaseDashboard,
        requiresReleaseDashboardAccess: true,
        children: [
            { key: '/release-dashboard', label: '发布看板', collapsedLabel: '发布', icon: iconReleaseDashboard, requiresReleaseDashboardAccess: true },
            { key: '/metrics/tasks', label: '任务度量', icon: iconTaskMetrics, requiresAdmin: true },
        ],
    },
    {
        key: 'group:system',
        label: '系统管理',
        collapsedLabel: '系统',
        icon: iconSystem,
        children: [
            // { key: '/admin/permissions', label: '权限管理', icon: iconAdminPermissions },
            { key: '/admin/spaces', label: '空间管理', icon: iconAdminSpaces, requiresAdmin: true },
            { key: '/admin/role-management', label: '角色管理', icon: iconAdminRoles, requiresRoleManagementAccess: true },
            { key: '/admin/resource-pool', label: '资源池', icon: iconResourcePool, requiresResourcePoolAccess: true },
            { key: '/metrics', label: '数据与度量', icon: iconMetrics, requiresAdmin: true },
        ],
    },
    {
        key: 'group:capability',
        label: '能力中心',
        collapsedLabel: '能力',
        icon: iconCapability,
        children: [
            { key: '/skills', label: 'SkillHub', icon: iconSkills },
            { key: '/agent-management', label: 'AgentHub', icon: iconAgent },
            { key: '/workflows', label: 'Workflow', icon: iconWorkflow },
            { key: '/agent-mcp', label: 'MCP', icon: iconAgentMcp },
            { key: '/knowledge-bases', label: '上下文引擎', icon: iconKnowledge, hidden: true },
        ],
    },
    {
        key: 'group:creative',
        label: 'AI创新探索',
        collapsedLabel: '创新',
        icon: iconWrap(<IconBulb size={20} stroke={1.8} aria-hidden />),
        children: [
            { key: '/creative/topics', label: '议题列表', icon: iconCreativeTopics },
            { key: '/creative/topics-statistics', label: '议题统计', icon: iconCreativeStatistics },
        ],
    },
];

/**
 * 管理中心：原「管理（ADMIN）」分组浓缩出的单一入口，固定渲染在左侧底部（代理配置上方），仅超管可见。
 * 点击进入 AdminLayout 二级壳，下属空间管理 / 角色管理。
 */
export const adminCenterNav: AdminCenterNav = {
    key: '/admin',
    label: '管理中心',
    icon: adminCenterIcon,
    items: [
        { key: '/admin/spaces', label: '空间管理', icon: iconAdminSpaces },
        // { key: '/admin/permissions', label: '权限管理', icon: iconAdminPermissions },
        { key: '/admin/role-management', label: '角色管理', icon: iconAdminRoles },
    ],
};

function isSidebarItemVisible(item: SidebarNavItem, isAdmin: boolean, options?: SidebarVisibilityOptions) {
    if (item.hidden) return false;
    if (item.requiresAdmin && !isAdmin) return false;
    if (item.requiresRoleManagementAccess && !isAdmin && options?.showRoleManagement !== true) return false;
    if (item.requiresSystemManagementAccess && !isAdmin && options?.showSystemManagement !== true && options?.showResourcePool !== true) return false;
    if (item.requiresResourcePoolAccess && !canAccessResourcePool(isAdmin, options?.showResourcePool)) return false;
    if (item.requiresReleaseDashboardAccess && !isAdmin && options?.showReleaseDashboard !== true) return false;
    // 用例管理只认能力位（testCaseAccess.enabled），超管也不豁免
    if (item.requiresTestCaseAccess && options?.showTestCaseManagement !== true) return false;
    if (item.key === '/project-space/space-management') return options?.showProjectSpaceConfig === true;
    return true;
}

/**
 * 可见的主导航树：保留分组结构，逐层按 hidden 与权限条件过滤；
 * 子项被过滤干净的分组节点会被整体丢弃。
 */
export function getVisibleSidebarNav(isAdmin: boolean, options?: SidebarVisibilityOptions): SidebarNavItem[] {
    return sidebarNav.reduce<SidebarNavItem[]>((acc, node) => {
        if (!isSidebarItemVisible(node, isAdmin, options)) return acc;
        if (node.children) {
            const children = node.children.filter((child) => isSidebarItemVisible(child, isAdmin, options));
            if (children.length === 0) return acc;
            acc.push({ ...node, children });
        } else {
            acc.push(node);
        }
        return acc;
    }, []);
}

/** 展开后的全部叶子项（不含分组标题），用于 key 查找与选中态匹配。 */
function flattenLeaves(): SidebarNavItem[] {
    return sidebarNav.flatMap((node) => (node.children ? node.children : [node]));
}

export function findSidebarItemByKey(key: string) {
    return [...flattenLeaves(), ...adminCenterNav.items].find((item) => item.key === key);
}

export function getSidebarSelectedKey(pathname: string, overrideKey?: string) {
    if (overrideKey && findSidebarItemByKey(overrideKey)) {
        return overrideKey;
    }
    if (pathname === '/' || pathname === '/topics' || pathname.startsWith('/topics/')) {
        return '/';
    }
    if (pathname === '/create' || pathname === '/requirements/create') {
        return '/';
    }
    // 项目空间根路径默认落在「项目管理」
    if (pathname === '/project-space') {
        return '/project-space/projects';
    }
    if (
        pathname === '/project-space/requirements-v2'
        || pathname.startsWith('/project-space/requirements-v2/')
        || pathname === '/project-space/requirements'
        || pathname.startsWith('/project-space/requirements/')
    ) {
        return REQUIREMENT_MANAGEMENT_MENU_KEY;
    }
    const match = flattenLeaves()
        .filter((item) => pathname === item.key || pathname.startsWith(`${item.key}/`))
        // 命中多个时取最长前缀，保证 /project-space/requirements/:id 命中需求管理而非空间根
        .sort((a, b) => b.key.length - a.key.length)[0];
    return match?.key;
}

/** 浏览器标签与 index.html 默认标题；未匹配到页面时回退到此值。 */
export const APP_DOCUMENT_TITLE = 'Gate Codrive';

/**
 * 当前路由对应的浏览器标签标题。
 * 有侧栏的页面用菜单 label，避免和导航文案分叉；没有独立菜单的路由单独映射。
 */
export function getPageTitle(pathname: string): string {
    if (
        pathname === '/login'
        || pathname === '/ball'
        || pathname === '/launcher'
    ) {
        return APP_DOCUMENT_TITLE;
    }

    // 这些路径在侧栏选中态上会落到工作台，不能用菜单 label 当标题
    if (pathname === '/create' || pathname === '/requirements/create') {
        return '创建需求';
    }

    if (pathname.startsWith('/board/')) {
        return '需求看板';
    }

    if (pathname === '/admin') {
        return '管理中心';
    }

    const selectedKey = getSidebarSelectedKey(pathname);
    const sidebarLabel = selectedKey ? findSidebarItemByKey(selectedKey)?.label : undefined;
    if (sidebarLabel) {
        return sidebarLabel;
    }

    return APP_DOCUMENT_TITLE;
}

/** 详情页用实体标题覆盖标签；无标题时保持侧栏 getPageTitle。抽屉预览不要传 title。 */
export function useDocumentTitle(title?: string | null) {
    useEffect(() => {
        const next = title?.trim();
        if (!next) return;
        setDocumentTitle(next);
        return () => {
            setDocumentTitle(getPageTitle(window.location.pathname));
        };
    }, [title]);
}
