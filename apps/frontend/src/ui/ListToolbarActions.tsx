import { IconPlus } from '@/ui/icons';
import { Button } from '@gate/gate-ui';
import type { ButtonProps } from '@gate/gate-ui';
import type { ReactNode } from 'react';

import { SearchInput } from './SearchInput';

type GateButtonProps = Omit<ButtonProps, 'leftSection' | 'type'>;

export interface CreateButtonProps extends GateButtonProps {
    children: ReactNode;
    iconSize?: 14 | 16;
}

export const ListSearchInput = SearchInput;

function AddIcon({ size }: { size: 14 | 16 }) {
    return <IconPlus size={size} className={size === 14 ? 'size-[14px] shrink-0' : 'size-4 shrink-0'} aria-hidden />;
}

export function CreateButton({ children, iconSize = 16, ...props }: CreateButtonProps) {
    return (
        <Button type="primary" size="md" leftSection={<AddIcon size={iconSize} />} {...props}>
            {children}
        </Button>
    );
}
