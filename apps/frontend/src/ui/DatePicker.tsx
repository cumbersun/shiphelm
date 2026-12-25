import { ConfigProvider, DatePicker as AntDatePicker } from 'antd';
import zhCN from 'antd/locale/zh_CN';
import dayjs, { type Dayjs } from 'dayjs';
import { ChevronLeft, ChevronRight } from 'lucide-react';
import {
    forwardRef,
    useCallback,
    useEffect,
    useImperativeHandle,
    useMemo,
    useState,
    type ComponentType,
    type CSSProperties,
    type ReactNode,
} from 'react';
import { Popover, type FloatingPosition } from './Popover';
import {
    buildCalendarMonthGrid,
    formatDateRangeValue,
    formatDateValue,
    isDateDisabled,
    isSameCalendarDay,
    isValidDate,
    normalizeDateRange,
    toDayjs,
    toDayjsRange,
    type DateRangeValue,
} from './datePickerUtils';

export interface DatePickerRef {
    openDropdown: () => void;
    closeDropdown: () => void;
    toggleDropdown?: () => void;
    focus?: () => void;
}

export type DateRangePickerRef = DatePickerRef;

export interface DatePickerTargetProps {
    value?: string;
    onClick?: () => void;
    disabled?: boolean;
    dropdownOpened?: boolean;
    'data-dropdown-open'?: boolean;
}

interface BaseDesktopPickerProps {
    locale?: string;
    inputFormat?: string;
    placeholder?: string;
    disabled?: boolean;
    readOnly?: boolean;
    error?: ReactNode | boolean;
    withClear?: boolean;
    hideIcons?: boolean;
    size?: 'xs' | 'sm' | 'md' | 'lg' | 'xl' | string;
    type?: string;
    w?: string | number;
    h?: string | number;
    r?: string | number;
    px?: string | number;
    fz?: string | number;
    fw?: string | number;
    placeholderFw?: string | number;
    className?: string;
    style?: CSSProperties;
    'aria-label'?: string;
    id?: string;
    name?: string;
    initiallyOpened?: boolean;
    withinPortal?: boolean;
    zIndex?: number;
    modal?: boolean;
    dropdownPosition?: FloatingPosition;
    popoverOffset?: number;
    onDropdownOpen?: () => void;
    onDropdownClose?: () => void;
    footerSection?: ReactNode;
    topSection?: ReactNode;
    minDate?: Date;
    maxDate?: Date;
    excludeDate?: (date: Date) => boolean;
    targetComponent?: ComponentType<DatePickerTargetProps>;
    onClear?: () => void;
}

export interface DatePickerDesktopProps extends BaseDesktopPickerProps {
    value?: Date | null;
    defaultValue?: Date | null;
    onChange?: (value: Date | null) => void;
}

export interface DateTimePickerDesktopProps extends DatePickerDesktopProps {
    withSeconds?: boolean;
    confirmLabel?: string;
}

export interface DateRangePickerDesktopProps extends BaseDesktopPickerProps {
    value?: DateRangeValue | null;
    defaultValue?: DateRangeValue | null;
    onChange?: (value: DateRangeValue) => void;
    startTimePlaceholder?: string;
    endTimePlaceholder?: string;
    allowSingleDateInRange?: boolean;
}

export interface DateTimeRangePickerDesktopProps extends DateRangePickerDesktopProps {
    withSeconds?: boolean;
    confirmLabel?: string;
}

function toCssDimension(value: string | number | undefined): string | undefined {
    if (value === undefined) return undefined;
    return typeof value === 'number' ? `${value}px` : value;
}

function mapAntSize(size?: string): 'small' | 'middle' | 'large' {
    if (size === 'xs' || size === 'sm') return 'small';
    if (size === 'lg' || size === 'xl') return 'large';
    return 'middle';
}

function buildInputStyle(props: BaseDesktopPickerProps): CSSProperties {
    return {
        ...(props.w !== undefined ? { width: toCssDimension(props.w) } : {}),
        ...(props.h !== undefined ? { height: toCssDimension(props.h) } : {}),
        ...(props.r !== undefined ? { borderRadius: toCssDimension(props.r) } : {}),
        ...(props.px !== undefined ? { paddingInline: toCssDimension(props.px) } : {}),
        ...(props.fz !== undefined ? { fontSize: toCssDimension(props.fz) } : {}),
        ...(props.fw !== undefined ? { fontWeight: props.fw } : {}),
        ...props.style,
    };
}

const WEEKDAY_LABELS_ZH = ['一', '二', '三', '四', '五', '六', '日'];
const WEEKDAY_LABELS_EN = ['Mo', 'Tu', 'We', 'Th', 'Fr', 'Sa', 'Su'];

function usePickerOpenState(
    initiallyOpened: boolean | undefined,
    disabled: boolean | undefined,
    onDropdownOpen?: () => void,
    onDropdownClose?: () => void,
) {
    const [open, setOpenState] = useState(Boolean(initiallyOpened && !disabled));

    const setOpen = useCallback(
        (next: boolean) => {
            if (disabled && next) return;
            setOpenState((prev) => {
                if (prev === next) return prev;
                if (next) onDropdownOpen?.();
                else onDropdownClose?.();
                return next;
            });
        },
        [disabled, onDropdownOpen, onDropdownClose],
    );

    useEffect(() => {
        if (disabled && open) {
            setOpen(false);
        }
    }, [disabled, open, setOpen]);

    return { open, setOpen };
}

function CustomCalendarPanel({
    mode,
    withTime,
    withSeconds,
    confirmLabel = '确定',
    locale = 'zh',
    singleValue,
    rangeValue,
    allowSingleDateInRange,
    minDate,
    maxDate,
    excludeDate,
    topSection,
    footerSection,
    onSelectSingle,
    onSelectRange,
    onClose,
}: {
    mode: 'single' | 'range';
    withTime?: boolean;
    withSeconds?: boolean;
    confirmLabel?: string;
    locale?: string;
    singleValue?: Date | null;
    rangeValue?: DateRangeValue | null;
    allowSingleDateInRange?: boolean;
    minDate?: Date;
    maxDate?: Date;
    excludeDate?: (date: Date) => boolean;
    topSection?: ReactNode;
    footerSection?: ReactNode;
    onSelectSingle?: (date: Date | null) => void;
    onSelectRange?: (range: DateRangeValue) => void;
    onClose: () => void;
}) {
    const initialAnchor = useMemo(() => {
        if (mode === 'single' && isValidDate(singleValue)) return singleValue;
        if (mode === 'range' && isValidDate(rangeValue?.[0])) return rangeValue[0];
        return new Date();
    }, [mode, singleValue, rangeValue]);

    const [viewYear, setViewYear] = useState(initialAnchor.getFullYear());
    const [viewMonth, setViewMonth] = useState(initialAnchor.getMonth());
    const [draftSingle, setDraftSingle] = useState<Date | null>(isValidDate(singleValue) ? singleValue : null);
    const [draftRange, setDraftRange] = useState<DateRangeValue>(
        rangeValue ? [rangeValue[0] ?? null, rangeValue[1] ?? null] : [null, null],
    );
    const [timeText, setTimeText] = useState(() => {
        const d = isValidDate(singleValue) ? dayjs(singleValue) : dayjs().startOf('day');
        return d.format(withSeconds ? 'HH:mm:ss' : 'HH:mm');
    });

    useEffect(() => {
        setDraftSingle(isValidDate(singleValue) ? singleValue : null);
    }, [singleValue]);

    useEffect(() => {
        setDraftRange(rangeValue ? [rangeValue[0] ?? null, rangeValue[1] ?? null] : [null, null]);
    }, [rangeValue]);

    const cells = useMemo(() => buildCalendarMonthGrid(viewYear, viewMonth), [viewYear, viewMonth]);
    const isZh = locale.toLowerCase().startsWith('zh');
    const weekdays = isZh ? WEEKDAY_LABELS_ZH : WEEKDAY_LABELS_EN;
    const today = useMemo(() => new Date(), []);

    const goMonth = (delta: number) => {
        const next = new Date(viewYear, viewMonth + delta, 1);
        setViewYear(next.getFullYear());
        setViewMonth(next.getMonth());
    };

    const applyTimeToDate = (date: Date): Date => {
        if (!withTime) return date;
        const parts = timeText.split(':').map((p) => Number.parseInt(p, 10));
        const h = Number.isFinite(parts[0]) ? Math.min(23, Math.max(0, parts[0])) : 0;
        const m = Number.isFinite(parts[1]) ? Math.min(59, Math.max(0, parts[1])) : 0;
        const s = withSeconds && Number.isFinite(parts[2]) ? Math.min(59, Math.max(0, parts[2])) : 0;
        return new Date(date.getFullYear(), date.getMonth(), date.getDate(), h, m, s);
    };

    const handleDayClick = (day: Date) => {
        if (isDateDisabled(day, { minDate, maxDate, excludeDate })) return;

        if (mode === 'single') {
            const nextDate = applyTimeToDate(day);
            setDraftSingle(nextDate);
            if (!withTime) {
                onSelectSingle?.(nextDate);
                onClose();
            }
            return;
        }

        const [start, end] = draftRange;
        if (!start || (start && end)) {
            const nextRange: DateRangeValue = [day, null];
            setDraftRange(nextRange);
            onSelectRange?.(nextRange);
        } else {
            if (!allowSingleDateInRange && isSameCalendarDay(start, day)) {
                return;
            }
            const normalized = normalizeDateRange(start, day);
            setDraftRange(normalized);
            onSelectRange?.(normalized);
            if (!withTime) {
                onClose();
            }
        }
    };

    const handleConfirmTime = () => {
        if (mode === 'single') {
            const base = draftSingle ?? new Date();
            onSelectSingle?.(applyTimeToDate(base));
        } else {
            onSelectRange?.(draftRange);
        }
        onClose();
    };

    return (
        <div
            role="dialog"
            className="shiphelm-datepicker-panel"
            data-mode={mode}
            data-view="date"
            onMouseDown={(event) => event.stopPropagation()}
        >
            {topSection ? <div className="shiphelm-datepicker-top">{topSection}</div> : null}
            <div className="shiphelm-datepicker-header">
                <button
                    type="button"
                    className="shiphelm-datepicker-nav"
                    aria-label={isZh ? '上个月' : 'Previous month'}
                    onClick={() => goMonth(-1)}
                >
                    <ChevronLeft size={14} />
                </button>
                <span className="shiphelm-datepicker-month">
                    {isZh ? `${viewYear}年${viewMonth + 1}月` : dayjs(new Date(viewYear, viewMonth, 1)).format('MMM YYYY')}
                </span>
                <button
                    type="button"
                    className="shiphelm-datepicker-nav"
                    aria-label={isZh ? '下个月' : 'Next month'}
                    onClick={() => goMonth(1)}
                >
                    <ChevronRight size={14} />
                </button>
            </div>

            <div className="shiphelm-datepicker-weekdays">
                {weekdays.map((wd) => (
                    <span key={wd} className="shiphelm-datepicker-weekday">{wd}</span>
                ))}
            </div>

            <div className="shiphelm-datepicker-grid">
                {cells.map((cell) => {
                    const isOutside = cell.getMonth() !== viewMonth;
                    const isDisabled = isDateDisabled(cell, { minDate, maxDate, excludeDate });
                    const isToday = isSameCalendarDay(cell, today);
                    const isSelected = mode === 'single'
                        ? isSameCalendarDay(cell, draftSingle)
                        : isSameCalendarDay(cell, draftRange[0]) || isSameCalendarDay(cell, draftRange[1]);
                    const isInRange = mode === 'range'
                        && isValidDate(draftRange[0])
                        && isValidDate(draftRange[1])
                        && cell.getTime() > draftRange[0].getTime()
                        && cell.getTime() < draftRange[1].getTime();

                    return (
                        <button
                            key={cell.toISOString()}
                            type="button"
                            disabled={isDisabled}
                            className="shiphelm-datepicker-day"
                            data-outside={isOutside || undefined}
                            data-today={isToday || undefined}
                            data-selected={isSelected || undefined}
                            data-in-range={isInRange || undefined}
                            onClick={() => handleDayClick(cell)}
                        >
                            {cell.getDate()}
                        </button>
                    );
                })}
            </div>

            {withTime ? (
                <div className="shiphelm-datepicker-time-bar">
                    <input
                        type="time"
                        step={withSeconds ? 1 : 60}
                        className="shiphelm-datepicker-time-input"
                        value={timeText}
                        onChange={(event) => setTimeText(event.target.value)}
                    />
                    <button
                        type="button"
                        className="shiphelm-datepicker-confirm"
                        onClick={handleConfirmTime}
                    >
                        {confirmLabel}
                    </button>
                </div>
            ) : null}

            {footerSection ? <div className="shiphelm-datepicker-footer">{footerSection}</div> : null}
        </div>
    );
}

function createSinglePicker(withTime: boolean) {
    return forwardRef<DatePickerRef, DateTimePickerDesktopProps>((props, ref) => {
        const {
            value,
            defaultValue,
            onChange,
            onClear,
            locale = 'zh',
            inputFormat = withTime ? 'YYYY/MM/DD HH:mm:ss' : 'YYYY/MM/DD',
            withSeconds = true,
            confirmLabel = '确定',
            placeholder,
            disabled = false,
            readOnly = false,
            error,
            withClear = true,
            hideIcons = false,
            size,
            className,
            'aria-label': ariaLabel,
            id,
            name,
            initiallyOpened = false,
            withinPortal = true,
            zIndex = 1050,
            dropdownPosition = 'bottom-start',
            popoverOffset = 4,
            onDropdownOpen,
            onDropdownClose,
            footerSection,
            topSection,
            minDate,
            maxDate,
            excludeDate,
            targetComponent: TargetComponent,
        } = props;

        const [internalValue, setInternalValue] = useState<Date | null>(defaultValue ?? null);
        const isControlled = value !== undefined;
        const currentValue = isControlled ? value : internalValue;
        const { open, setOpen } = usePickerOpenState(initiallyOpened, disabled, onDropdownOpen, onDropdownClose);

        const handleValueChange = useCallback(
            (next: Date | null) => {
                if (!isControlled) setInternalValue(next);
                onChange?.(next);
                if (next === null) onClear?.();
            },
            [isControlled, onChange, onClear],
        );

        useImperativeHandle(
            ref,
            () => ({
                openDropdown: () => setOpen(true),
                closeDropdown: () => setOpen(false),
                toggleDropdown: () => setOpen(!open),
            }),
            [open, setOpen],
        );

        const disabledDate = useCallback(
            (current: Dayjs) => isDateDisabled(current.toDate(), { minDate, maxDate, excludeDate }),
            [minDate, maxDate, excludeDate],
        );

        if (TargetComponent) {
            const displayValue = formatDateValue(currentValue, inputFormat);
            const trigger = (
                <div
                    className={className ? `shiphelm-datepicker-target-wrap ${className}` : 'shiphelm-datepicker-target-wrap'}
                    style={buildInputStyle(props)}
                    onClick={() => {
                        if (!disabled && !readOnly) setOpen(!open);
                    }}
                >
                    <TargetComponent
                        value={displayValue}
                        disabled={disabled}
                        dropdownOpened={open}
                        data-dropdown-open={open}
                        onClick={() => {
                            if (!disabled && !readOnly) setOpen(!open);
                        }}
                    />
                </div>
            );

            return (
                <Popover
                    mode="controlled"
                    opened={open}
                    onOpenChange={setOpen}
                    position={dropdownPosition}
                    offset={popoverOffset}
                    withinPortal={withinPortal}
                    zIndex={zIndex}
                    disabled={disabled}
                    content={(
                        <CustomCalendarPanel
                            mode="single"
                            withTime={withTime}
                            withSeconds={withSeconds}
                            confirmLabel={confirmLabel}
                            locale={locale}
                            singleValue={currentValue}
                            minDate={minDate}
                            maxDate={maxDate}
                            excludeDate={excludeDate}
                            topSection={topSection}
                            footerSection={footerSection}
                            onSelectSingle={handleValueChange}
                            onClose={() => setOpen(false)}
                        />
                    )}
                >
                    {trigger}
                </Popover>
            );
        }

        const isZh = locale.toLowerCase().startsWith('zh');
        const pickerNode = (
            <AntDatePicker
                id={id}
                name={name}
                aria-label={ariaLabel}
                className={className ? `shiphelm-datepicker-input ${className}` : 'shiphelm-datepicker-input'}
                style={buildInputStyle(props)}
                size={mapAntSize(size)}
                status={error ? 'error' : undefined}
                disabled={disabled}
                inputReadOnly={readOnly}
                format={inputFormat}
                placeholder={placeholder}
                allowClear={withClear}
                suffixIcon={hideIcons ? null : undefined}
                showTime={withTime ? { showSecond: withSeconds } : false}
                value={toDayjs(currentValue)}
                open={open}
                onOpenChange={setOpen}
                disabledDate={minDate || maxDate || excludeDate ? disabledDate : undefined}
                renderExtraFooter={footerSection ? () => footerSection : undefined}
                getPopupContainer={withinPortal ? undefined : (triggerNode) => triggerNode.parentElement ?? document.body}
                styles={{ popup: { root: { zIndex } } }}
                onChange={(nextDayjs) => {
                    handleValueChange(nextDayjs ? nextDayjs.toDate() : null);
                }}
            />
        );

        return isZh ? <ConfigProvider locale={zhCN}>{pickerNode}</ConfigProvider> : pickerNode;
    });
}

function createRangePicker(withTime: boolean) {
    return forwardRef<DateRangePickerRef, DateTimeRangePickerDesktopProps>((props, ref) => {
        const {
            value,
            defaultValue,
            onChange,
            onClear,
            locale = 'zh',
            inputFormat = withTime ? 'YYYY/MM/DD HH:mm:ss' : 'YYYY/MM/DD',
            withSeconds = true,
            confirmLabel = '确定',
            placeholder,
            startTimePlaceholder,
            endTimePlaceholder,
            allowSingleDateInRange = true,
            disabled = false,
            readOnly = false,
            error,
            withClear = true,
            hideIcons = false,
            size,
            className,
            'aria-label': ariaLabel,
            id,
            initiallyOpened = false,
            withinPortal = true,
            zIndex = 1050,
            dropdownPosition = 'bottom-start',
            popoverOffset = 4,
            onDropdownOpen,
            onDropdownClose,
            footerSection,
            topSection,
            minDate,
            maxDate,
            excludeDate,
            targetComponent: TargetComponent,
        } = props;

        const [internalValue, setInternalValue] = useState<DateRangeValue>(defaultValue ?? [null, null]);
        const isControlled = value !== undefined;
        const currentValue: DateRangeValue = isControlled ? (value ?? [null, null]) : internalValue;
        const { open, setOpen } = usePickerOpenState(initiallyOpened, disabled, onDropdownOpen, onDropdownClose);

        const handleRangeChange = useCallback(
            (next: DateRangeValue) => {
                if (!isControlled) setInternalValue(next);
                onChange?.(next);
                if (!next[0] && !next[1]) onClear?.();
            },
            [isControlled, onChange, onClear],
        );

        useImperativeHandle(
            ref,
            () => ({
                openDropdown: () => setOpen(true),
                closeDropdown: () => setOpen(false),
                toggleDropdown: () => setOpen(!open),
            }),
            [open, setOpen],
        );

        const disabledDate = useCallback(
            (current: Dayjs) => isDateDisabled(current.toDate(), { minDate, maxDate, excludeDate }),
            [minDate, maxDate, excludeDate],
        );

        if (TargetComponent) {
            const displayValue = formatDateRangeValue(currentValue, inputFormat);
            const trigger = (
                <div
                    className={className ? `shiphelm-datepicker-target-wrap ${className}` : 'shiphelm-datepicker-target-wrap'}
                    style={buildInputStyle(props)}
                    onClick={() => {
                        if (!disabled && !readOnly) setOpen(!open);
                    }}
                >
                    <TargetComponent
                        value={displayValue}
                        disabled={disabled}
                        dropdownOpened={open}
                        data-dropdown-open={open}
                        onClick={() => {
                            if (!disabled && !readOnly) setOpen(!open);
                        }}
                    />
                </div>
            );

            return (
                <Popover
                    mode="controlled"
                    opened={open}
                    onOpenChange={setOpen}
                    position={dropdownPosition}
                    offset={popoverOffset}
                    withinPortal={withinPortal}
                    zIndex={zIndex}
                    disabled={disabled}
                    content={(
                        <CustomCalendarPanel
                            mode="range"
                            withTime={withTime}
                            withSeconds={withSeconds}
                            confirmLabel={confirmLabel}
                            locale={locale}
                            rangeValue={currentValue}
                            allowSingleDateInRange={allowSingleDateInRange}
                            minDate={minDate}
                            maxDate={maxDate}
                            excludeDate={excludeDate}
                            topSection={topSection}
                            footerSection={footerSection}
                            onSelectRange={handleRangeChange}
                            onClose={() => setOpen(false)}
                        />
                    )}
                >
                    {trigger}
                </Popover>
            );
        }

        const isZh = locale.toLowerCase().startsWith('zh');
        const placeholders: [string, string] = [
            startTimePlaceholder ?? placeholder ?? (isZh ? '开始日期' : 'Start date'),
            endTimePlaceholder ?? (isZh ? '结束日期' : 'End date'),
        ];

        const pickerNode = (
            <AntDatePicker.RangePicker
                id={id}
                aria-label={ariaLabel}
                className={className ? `shiphelm-datepicker-input ${className}` : 'shiphelm-datepicker-input'}
                style={buildInputStyle(props)}
                size={mapAntSize(size)}
                status={error ? 'error' : undefined}
                disabled={disabled}
                inputReadOnly={readOnly}
                format={inputFormat}
                placeholder={placeholders}
                allowClear={withClear}
                allowEmpty={[allowSingleDateInRange, allowSingleDateInRange]}
                suffixIcon={hideIcons ? null : undefined}
                showTime={withTime ? { showSecond: withSeconds } : false}
                value={toDayjsRange(currentValue)}
                open={open}
                onOpenChange={setOpen}
                disabledDate={minDate || maxDate || excludeDate ? disabledDate : undefined}
                renderExtraFooter={footerSection ? () => footerSection : undefined}
                getPopupContainer={withinPortal ? undefined : (triggerNode) => triggerNode.parentElement ?? document.body}
                styles={{ popup: { root: { zIndex } } }}
                onChange={(nextRange) => {
                    if (!nextRange) {
                        handleRangeChange([null, null]);
                        return;
                    }
                    handleRangeChange([
                        nextRange[0] ? nextRange[0].toDate() : null,
                        nextRange[1] ? nextRange[1].toDate() : null,
                    ]);
                }}
            />
        );

        return isZh ? <ConfigProvider locale={zhCN}>{pickerNode}</ConfigProvider> : pickerNode;
    });
}

export const DatePickerDesktop = createSinglePicker(false);
DatePickerDesktop.displayName = 'DatePickerDesktop';

export const DateTimePickerDesktop = createSinglePicker(true);
DateTimePickerDesktop.displayName = 'DateTimePickerDesktop';

export const DateRangePickerDesktop = createRangePicker(false);
DateRangePickerDesktop.displayName = 'DateRangePickerDesktop';

export const DateTimeRangePickerDesktop = createRangePicker(true);
DateTimeRangePickerDesktop.displayName = 'DateTimeRangePickerDesktop';
