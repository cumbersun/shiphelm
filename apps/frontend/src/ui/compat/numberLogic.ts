export interface NumberConstraintOptions {
    min?: number;
    max?: number;
    step?: number;
    precision?: number;
    decimalScale?: number;
    allowDecimal?: boolean;
    allowNegative?: boolean;
}

export function resolveDecimalScale(options: Pick<NumberConstraintOptions, 'precision' | 'decimalScale' | 'allowDecimal'>): number | undefined {
    if (options.allowDecimal === false) return 0;
    if (typeof options.decimalScale === 'number' && options.decimalScale >= 0) {
        return Math.floor(options.decimalScale);
    }
    if (typeof options.precision === 'number' && options.precision >= 0) {
        return Math.floor(options.precision);
    }
    return undefined;
}

export function sanitizeNumericText(
    raw: string,
    options: Pick<NumberConstraintOptions, 'allowDecimal' | 'allowNegative' | 'precision' | 'decimalScale'> = {},
): string {
    const allowDecimal = options.allowDecimal !== false && resolveDecimalScale(options) !== 0;
    const allowNegative = options.allowNegative !== false;

    let result = '';
    let hasDecimal = false;
    let hasSign = false;

    for (let i = 0; i < raw.length; i += 1) {
        const ch = raw[i];
        if (ch >= '0' && ch <= '9') {
            result += ch;
        } else if (ch === '-' && allowNegative && !hasSign && result.length === 0) {
            hasSign = true;
            result += ch;
        } else if (ch === '.' && allowDecimal && !hasDecimal) {
            hasDecimal = true;
            result += ch;
        }
    }

    const scale = resolveDecimalScale(options);
    if (scale !== undefined && scale > 0 && hasDecimal) {
        const [intPart, fracPart = ''] = result.split('.');
        result = `${intPart}.${fracPart.slice(0, scale)}`;
    }

    return result;
}

export function clampNumber(value: number, min?: number, max?: number): number {
    let next = value;
    if (typeof min === 'number' && Number.isFinite(min) && next < min) {
        next = min;
    }
    if (typeof max === 'number' && Number.isFinite(max) && next > max) {
        next = max;
    }
    return next;
}

export function roundToScale(value: number, scale?: number): number {
    if (scale === undefined || !Number.isFinite(scale) || scale < 0) return value;
    const digits = Math.floor(scale);
    const factor = 10 ** digits;
    return Math.round((value + Math.sign(value) * Number.EPSILON) * factor) / factor;
}

export function parseNumberInputValue(
    raw: string,
    options: NumberConstraintOptions = {},
): number | string {
    const cleaned = sanitizeNumericText(raw, options);
    if (cleaned === '' || cleaned === '-' || cleaned === '.' || cleaned === '-.') {
        return cleaned;
    }
    const parsed = Number(cleaned);
    if (!Number.isFinite(parsed)) {
        return '';
    }
    return parsed;
}

export function stepNumberValue(
    current: number | string | undefined,
    direction: 1 | -1,
    options: NumberConstraintOptions = {},
): number {
    const step = typeof options.step === 'number' && Number.isFinite(options.step) && options.step > 0 ? options.step : 1;
    const scale = resolveDecimalScale(options);
    const base = typeof current === 'number' && Number.isFinite(current)
        ? current
        : typeof current === 'string' && current.trim() !== '' && Number.isFinite(Number(current))
            ? Number(current)
            : (typeof options.min === 'number' && Number.isFinite(options.min) ? options.min : 0);

    const stepped = base + direction * step;
    const rounded = scale !== undefined ? roundToScale(stepped, scale) : Number(stepped.toPrecision(12));
    return clampNumber(rounded, options.min, options.max);
}
