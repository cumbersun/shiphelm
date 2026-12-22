import type { FormInstance } from 'antd';

type FieldNamePath = string | number | Array<string | number>;

type ValidationErrorInfo = {
    errorFields?: Array<{
        name?: FieldNamePath;
    }>;
};

export function scrollToFirstFormError(form: FormInstance, errorInfo: unknown) {
    const firstErrorName = (errorInfo as ValidationErrorInfo | undefined)?.errorFields?.[0]?.name;
    if (!firstErrorName) return;

    window.setTimeout(() => {
        form.scrollToField(firstErrorName, {
            behavior: 'smooth',
            block: 'center',
            focus: true,
        });
    }, 0);
}
