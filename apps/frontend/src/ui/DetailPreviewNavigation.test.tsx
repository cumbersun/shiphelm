import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { DetailPreviewNavigation } from './DetailPreviewNavigation';

describe('DetailPreviewNavigation', () => {
    it('switches through the supplied callbacks and preserves each disabled boundary', () => {
        const onPrevious = vi.fn();
        const onNext = vi.fn();
        const props = { previousLabel: '上一条需求', nextLabel: '下一条需求', onPrevious, onNext };
        const view = render(<DetailPreviewNavigation {...props} previousDisabled nextDisabled={false} />);
        fireEvent.click(screen.getByRole('button', { name: '上一条需求' }));
        fireEvent.click(screen.getByRole('button', { name: '下一条需求' }));
        expect(onPrevious).not.toHaveBeenCalled();
        expect(onNext).toHaveBeenCalledTimes(1);
        view.rerender(<DetailPreviewNavigation {...props} previousDisabled={false} nextDisabled />);
        fireEvent.click(screen.getByRole('button', { name: '上一条需求' }));
        fireEvent.click(screen.getByRole('button', { name: '下一条需求' }));
        expect(onPrevious).toHaveBeenCalledTimes(1);
        expect(onNext).toHaveBeenCalledTimes(1);
    });
});
