import type { BusinessModule } from '@/api/businessModuleApi';
import type { BusinessTreeResponse } from '@/api/parentBusinessApi';
import type { FeedbackAttributes } from '@/api/feedbackApi';

export function feedbackBusinessModules(tree: BusinessTreeResponse['list'], businessId: string): BusinessModule[] {
    const businesses = tree.flatMap((space) => (space.businesses ?? []).flatMap((business) => [business, ...(business.children ?? [])]));
    const modules = businesses.find((business) => business.id === businessId)?.modules ?? [];
    return modules.filter((module) => module.businessId === businessId && module.status === 'ACTIVE');
}

export function feedbackModuleSelection(attributes: FeedbackAttributes, modules: BusinessModule[]) {
    const legacyValue = !attributes.businessModuleId && attributes.businessModule ? `legacy:${attributes.businessModule}` : '';
    const options = modules.map((module) => ({ value: module.id, label: module.name }));
    // Keep the saved label visible if a module was disabled/removed or an old
    // record had only text; it is not offered as a new selectable value.
    const value = attributes.businessModuleId || legacyValue;
    if (value && !options.some((option) => option.value === value)) {
        return { value, options: [{ value, label: attributes.businessModule || '原业务模块', disabled: true }, ...options] };
    }
    return { value, options };
}
