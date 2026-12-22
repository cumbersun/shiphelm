import { render } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { DangerConfirmDialog } from '@/ui/DangerConfirmDialog';
import { RequirementConfirmDialogV5 } from '@/views/requirement-lifecycle/RequirementConfirmDialogV5';
import { hasBlockingCommandPaletteDialog } from './commandPaletteShortcut';

describe('command palette blocking confirmations', () => {
    it('ignores mounted but closed confirmations and blocks opened confirmations', () => {
        const { rerender } = render(
            <>
                <RequirementConfirmDialogV5
                    open={false}
                    onOpenChange={() => undefined}
                    title="终止需求"
                    confirmText="终止"
                    onConfirm={() => undefined}
                />
                <DangerConfirmDialog
                    open={false}
                    onOpenChange={() => undefined}
                    title="删除空间"
                    description="确认删除空间？"
                    onConfirm={() => undefined}
                />
            </>,
        );

        expect(hasBlockingCommandPaletteDialog(document)).toBe(false);

        rerender(
            <>
                <RequirementConfirmDialogV5
                    open
                    onOpenChange={() => undefined}
                    title="终止需求"
                    confirmText="终止"
                    onConfirm={() => undefined}
                />
                <DangerConfirmDialog
                    open={false}
                    onOpenChange={() => undefined}
                    title="删除空间"
                    description="确认删除空间？"
                    onConfirm={() => undefined}
                />
            </>,
        );

        expect(hasBlockingCommandPaletteDialog(document)).toBe(true);
    });
});
