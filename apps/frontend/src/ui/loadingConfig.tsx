import { ConfigProvider, type ConfigProviderProps } from 'antd';
import { ConcentricRing } from './ConcentricRing';

/** Keep native controls and their loading/disabled behavior; replace only indicators. */
export const loadingConfig = {
    spin: { indicator: <ConcentricRing size="var(--app-spin-size, 24px)" /> },
    button: { loadingIcon: <ConcentricRing size="1em" aria-hidden="true" /> },
    select: { loadingIcon: <ConcentricRing size={14} /> },
    cascader: { loadingIcon: <ConcentricRing size={14} /> },
} satisfies Pick<ConfigProviderProps, 'spin' | 'button' | 'select' | 'cascader'>;

/** Modal.confirm creates a separate React root and does not inherit the app provider. */
export function configureStaticLoading(theme: ConfigProviderProps['theme']) {
    ConfigProvider.config({
        holderRender: (children) => <ConfigProvider {...loadingConfig} theme={theme}>{children}</ConfigProvider>,
    });
}
