import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import { WorkflowBusinessLineCascader } from './WorkflowBusinessLineCascader';

const options = [{ id: 'parent-1', name: '产品研发', children: [{ id: 'child-1', name: '前端研发' }] }];

describe('WorkflowBusinessLineCascader', () => {
    it('allows selecting a first-level line or continuing to a second-level line', () => {
        const onChange = vi.fn();
        render(<WorkflowBusinessLineCascader options={options} value="" onChange={onChange} />);

        fireEvent.click(screen.getByTestId('workflow-business-line-trigger'));
        fireEvent.click(screen.getByTestId('workflow-business-line-option-parent-1'));
        expect(onChange).toHaveBeenLastCalledWith('parent-1');
        expect(screen.getByTestId('workflow-business-line-panel')).toBeTruthy();

        fireEvent.click(screen.getByTestId('workflow-business-line-option-parent-1-child-1'));
        expect(onChange).toHaveBeenLastCalledWith('child-1');
    });

    it('shows the full path for an existing second-level selection', () => {
        render(<WorkflowBusinessLineCascader options={options} value="child-1" onChange={vi.fn()} />);
        expect(screen.getByTestId('workflow-business-line-value').textContent).toBe('产品研发/前端研发');
    });
});
