/**
 * @file src/views/project-space/project-manage/detail/sidebar/projectBenefitIcons.tsx
 * @module project-space/project-manage
 * @description 项目收益达成字段 Figma 柱状趋势图标（14×14，侧栏 trigger / mirror 展示）。
 * @owner miquel-fe
 */
/** 收益达成 — 14px 柱状趋势图标。 */
export function ProjectBenefitTrendIcon() {
    return (
        <span className="block size-[14px] shrink-0" aria-hidden>
            <svg viewBox="0 0 14 14" fill="none" className="block size-full" aria-hidden>
                <path d="M3.43018 11.6243H2.37972V9.29102H3.43018V11.6243Z" fill="#A0A3A7" />
                <path d="M7.55452 11.6243H6.50407V8.12435H7.55452V11.6243Z" fill="#A0A3A7" />
                <path d="M11.6219 11.6243H10.5715V6.95768H11.6219V11.6243Z" fill="#A0A3A7" />
                <path d="M12.0588 2.49666L8.12077 6.69108C7.90874 6.91691 7.55692 6.93771 7.31982 6.73836L4.94548 4.7417L2.5153 7.13143L1.7793 6.38289L4.51196 3.6958C4.71297 3.49825 5.02421 3.47437 5.25195 3.63143L5.29639 3.66561L7.65763 5.65031L11.3439 1.78516L12.0588 2.49666Z" fill="#A0A3A7" />
            </svg>
        </span>
    );
}

export function ProjectBenefitIcon() {
    return <ProjectBenefitTrendIcon />;
}
