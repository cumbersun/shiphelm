import { PROPERTY_SEARCH_CLASS } from '@/ui/propertyPresentation';

/** Shared menu density for single/multiple business-line pickers in create/detail sidebars. */
export const SIDEBAR_BUSINESS_OPTION_HEIGHT = 32;
export const SIDEBAR_BUSINESS_SEARCH_HEIGHT = 32;
export const SIDEBAR_BUSINESS_PANEL_CLASS = [
    PROPERTY_SEARCH_CLASS,
    '[&_[data-cascader-option]]:!text-[13px]',
    '[&_[data-cascader-option]]:!font-normal',
    '[&_[data-cascader-option]]:!rounded-[6px]',
].join(' ');
