import personalIcon from '@/assets/hub/scope-personal.svg';
import organizationIcon from '@/assets/hub/scope-organization.svg';
import { EntityPropertyValue } from '@/components/advanced-entity/EntityPropertyValue';
import type { TagCategoryTone } from '@/ui/Tag';
import { IconLayoutGrid } from '@/ui/icons';

/** Hub 级别：「图标 + 文字」，无底色；图标色区分组织级 / 个人级。 */
export function HubScopeTag({ organization }: { organization: boolean }) {
    const mask = `url("${organization ? organizationIcon : personalIcon}") center / contain no-repeat`;
    return <EntityPropertyValue icon={<span
        aria-hidden
        className={`block size-[14px] shrink-0 ${organization ? 'bg-[var(--hub-scope-organization-fg)]' : 'bg-[var(--hub-scope-personal-fg)]'}`}
        style={{ mask, WebkitMask: mask }}
    />}>{organization ? '组织级' : '个人级'}</EntityPropertyValue>;
}

/** Hub 分类 / 使用场景：「图标 + 文字」，无底色；图标色沿用原分类 Tag 的 tone。 */
export function HubCategoryTag({ label, tone }: { label: string; tone: TagCategoryTone }) {
    return <EntityPropertyValue icon={<IconLayoutGrid
        size={14}
        stroke={1.5}
        aria-hidden
        className="shrink-0"
        style={{ color: `var(--hub-category-icon-${tone})` }}
    />}>{label}</EntityPropertyValue>;
}
