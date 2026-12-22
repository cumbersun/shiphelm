export function canAccessResourcePool(isSystemAdmin: boolean | undefined, isHrOrPmo: boolean | undefined): boolean {
    return isSystemAdmin === true || isHrOrPmo === true;
}
