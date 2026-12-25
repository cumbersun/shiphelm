/**
 * Public UI compatibility layer (complete 48-symbol coverage for legacy UI primitives).
 * Built on Tailwind CSS, `@radix-ui/react-popover`, `lucide-react`, and native React
 * with zero private UI package dependencies.
 */

// Form & button primitives
export { Button } from './Button';
export type {
    ButtonProps,
    ButtonSize,
    ButtonSlotClassNames,
    ButtonSlotStyles,
    ButtonVariantType,
} from './Button';

export { Input } from './Input';
export type {
    InputProps,
    InputSize,
    InputSlotClassNames,
    InputSlotStyles,
    InputWrapperProps,
} from './Input';

export { NumberInput, NumberInputV2 } from './NumberInput';
export type { NumberInputProps, NumberInputV2Props } from './NumberInput';

export { Textarea } from './Textarea';
export type {
    TextareaProps,
    TextareaSize,
    TextareaSlotClassNames,
    TextareaSlotStyles,
} from './Textarea';

export { Checkbox } from './Checkbox';
export type {
    CheckboxGroupProps,
    CheckboxProps,
    CheckboxSlotClassNames,
    CheckboxSlotStyles,
} from './Checkbox';

export { Radio, RadioGroup } from './Radio';
export type {
    RadioGroupProps,
    RadioProps,
    RadioSlotClassNames,
    RadioSlotStyles,
} from './Radio';

export { Switch } from './Switch';
export type { SwitchProps, SwitchSlotClassNames, SwitchSlotStyles } from './Switch';

// Feedback, status & display primitives
export { Alert } from './Alert';
export type { AlertProps, AlertType } from './Alert';

export {
    Notifications,
    NotificationsProvider,
    hideNotification,
    notifications,
    showNotification,
    updateNotification,
    useNotifications,
} from './Notifications';
export type {
    NotificationData,
    NotificationPosition,
    NotificationsProps,
    NotificationsProviderProps,
    NotificationType,
    UseNotificationsResult,
} from './Notifications';

export { Skeleton } from './Skeleton';
export type { SkeletonProps } from './Skeleton';

export { InlineLoading, Loading } from './Loading';
export type { InlineLoadingProps, LoadingProps } from './Loading';

export { Empty } from './Empty';
export type { EmptyProps, EmptySize, EmptySlotStyles } from './Empty';

export { Tag } from './Tag';
export type { TagProps } from './Tag';

export { Icon } from './Icon';
export type { IconProps } from './Icon';

export { Badge } from './Badge';
export type { BadgeProps, BadgeType } from './Badge';

export { ActionSheet } from './ActionSheet';
export type { ActionSheetAction, ActionSheetProps } from './ActionSheet';

// Theme & overlay primitives (Batch 2: S2-3b)
export { ThemeProvider, useCompatTheme } from './ThemeProvider';
export type {
    CompatColorScheme,
    CompatThemeConfig,
    CompatThemeContextValue,
    ThemeProviderProps,
} from './ThemeProvider';

export { Modal } from './Modal';
export type {
    ModalFooterProps,
    ModalHeaderProps,
    ModalProps,
    ModalSlotClassNames,
    ModalSlotStyles,
} from './Modal';

export { Popup } from './Popup';
export type {
    PopupPosition,
    PopupProps,
    PopupSlotClassNames,
    PopupSlotStyles,
} from './Popup';

export { Tooltip } from './Tooltip';
export type {
    TooltipEvents,
    TooltipProps,
    TooltipSlotClassNames,
    TooltipSlotStyles,
} from './Tooltip';

export { HoverCard } from './HoverCard';
export type {
    HoverCardProps,
    HoverCardSlotClassNames,
    HoverCardSlotStyles,
} from './HoverCard';

// Selectors & navigation primitives (Batch 2: S2-3b)
export {
    AsyncSearchMultiSelect,
    AsyncSearchSelect,
    MultiSelect,
    SearchMultiSelect,
    SearchSelect,
    Select,
} from './Select';
export type {
    AsyncSearchMultiSelectProps,
    AsyncSearchSelectProps,
    AsyncSelectExtraProps,
    AsyncSelectLoadOptions,
    AsyncSelectLoadResult,
    MultiSelectProps,
    SearchMultiSelectProps,
    SearchSelectProps,
    SelectBaseProps,
    SelectProps,
    SelectRenderOptionContext,
    SelectSize,
    SelectSlotClassNames,
    SelectSlotStyles,
    SelectTargetComponent,
    SelectTargetComponentProps,
} from './Select';
export type {
    NormalizedSelectGroup,
    NormalizedSelectOption,
    SelectData,
    SelectDataItem,
    SelectFilterFn,
    SelectOptionGroup,
    SelectOptionItem,
} from './selectLogic';

export { SelectItemCheckIcon } from './SelectItemCheckIcon';
export type { SelectItemCheckIconProps } from './SelectItemCheckIcon';

export { Selector } from './Selector';
export type {
    SelectorGroupProps,
    SelectorItemProps,
    SelectorSize,
} from './Selector';

export { Tabs } from './Tabs';
export type {
    TabsListProps,
    TabsPanelProps,
    TabsProps,
    TabsSize,
    TabsSlotClassNames,
    TabsSlotStyles,
    TabsTabProps,
    TabsVariantType,
} from './Tabs';

export { Avatar } from './Avatar';
export type { AvatarGroupProps, AvatarProps, AvatarSize } from './Avatar';

export { Pagination } from './Pagination';
export type { PaginationProps, PaginationSize } from './Pagination';
