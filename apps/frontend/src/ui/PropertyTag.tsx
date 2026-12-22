import { Tag, type TagProps } from './Tag';
import './propertyDisplay.css';

/** Compact metadata tag; default Tag and list densities remain unchanged. */
export const PROPERTY_TAG_CLASS = 'property-tag';
export function PropertyTag({ className, ...props }: TagProps) {
    return <Tag {...props} className={[PROPERTY_TAG_CLASS, className].filter(Boolean).join(' ')} />;
}
