import activeStar from '@/assets/hub/star-active.svg';
import inactiveStar from '@/assets/hub/star-inactive.svg';

/** Figma Table Cell_V5/star: 5488:675411 / 5488:675481. */
export function HubFavoriteIcon({ active }: { active: boolean }) {
    const mask = `url("${active ? activeStar : inactiveStar}") center / contain no-repeat`;
    return <span
        aria-hidden="true"
        className="inline-block h-4 w-4 shrink-0"
        style={{
            backgroundColor: active ? 'var(--color-function-star)' : 'var(--color-cmpt-checkbox-dis-active)',
            mask,
            WebkitMask: mask,
        }}
    />;
}
