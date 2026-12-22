import { ConcentricRing, type ConcentricRingProps } from './ConcentricRing';

export type InlineLoadingProps = ConcentricRingProps;

/** Small neutral loading feedback for uploads, inline saves and search. */
export function InlineLoading({ size = 12, ...props }: InlineLoadingProps) {
    return <ConcentricRing size={size} {...props} />;
}
