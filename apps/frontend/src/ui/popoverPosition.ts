export type FloatingPosition =
    | 'top'
    | 'top-start'
    | 'top-end'
    | 'bottom'
    | 'bottom-start'
    | 'bottom-end'
    | 'left'
    | 'left-start'
    | 'left-end'
    | 'right'
    | 'right-start'
    | 'right-end';

export interface RadixPlacement {
    side: 'top' | 'bottom' | 'left' | 'right';
    align: 'start' | 'center' | 'end';
}

export function parseFloatingPosition(position: FloatingPosition = 'bottom'): RadixPlacement {
    const [rawSide, rawAlign] = position.split('-') as [
        'top' | 'bottom' | 'left' | 'right',
        'start' | 'end' | undefined,
    ];
    const side: RadixPlacement['side'] =
        rawSide === 'top' || rawSide === 'bottom' || rawSide === 'left' || rawSide === 'right'
            ? rawSide
            : 'bottom';
    const align: RadixPlacement['align'] =
        rawAlign === 'start' || rawAlign === 'end' ? rawAlign : 'center';
    return { side, align };
}
