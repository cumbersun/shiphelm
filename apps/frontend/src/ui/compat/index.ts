/**
 * Public UI compatibility layer (Batch 1: Form & Feedback primitives).
 * Built on Tailwind CSS, lucide-react, and native React with zero private UI dependencies.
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
