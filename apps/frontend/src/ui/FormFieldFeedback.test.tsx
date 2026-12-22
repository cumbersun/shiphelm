import { Form } from 'antd';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeAll, afterAll, describe, expect, it, vi } from 'vitest';
import { FeedbackFormItem, RequiredFieldLabel, useFormFieldFeedback } from './FormFieldFeedback';

beforeAll(() => vi.stubGlobal('matchMedia', vi.fn().mockImplementation(query => ({ matches: false, media: query, addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn(), dispatchEvent: vi.fn() }))));
afterAll(() => vi.unstubAllGlobals());

function PeopleControl({ selectedIds = [], onSelectedIdsChange }: { selectedIds?: string[]; onSelectedIdsChange?: (ids: string[]) => void }) {
    const feedback = useFormFieldFeedback();
    return <button type="button" {...feedback} data-form-field-value="" onClick={() => onSelectedIdsChange?.(['person'])}>选择人员 {selectedIds.length}</button>;
}

describe('form field feedback', () => {
    it('keeps custom value triggers, associates errors, focuses the real control and clears errors after selection', async () => {
        const finish = vi.fn();
        const Harness = () => {
            const [form] = Form.useForm();
            return <Form form={form} onFinish={finish} onFinishFailed={() => form.getFieldInstance('people').focus()}>
                <FeedbackFormItem sidebar name="people" valuePropName="selectedIds" trigger="onSelectedIdsChange" rules={[{ required: true, type: 'array', min: 1, message: '请选择参与人' }]}><PeopleControl /></FeedbackFormItem>
                <button type="submit">创建</button>
            </Form>;
        };
        render(<Harness />);
        expect(screen.queryByText('请选择参与人')).toBeNull();
        fireEvent.click(screen.getByText('创建'));
        await screen.findByText('请选择参与人');
        const trigger = screen.getByRole('button', { name: '选择人员 0' });
        expect(trigger.getAttribute('aria-invalid')).toBe('true');
        expect(document.getElementById(trigger.getAttribute('aria-describedby')!)?.textContent).toContain('请选择参与人');
        expect(document.activeElement).toBe(trigger);
        expect(finish).not.toHaveBeenCalled();
        fireEvent.click(trigger);
        await waitFor(() => expect(screen.queryByText('请选择参与人')).toBeNull());
        expect(screen.getByRole('button', { name: '选择人员 1' }).getAttribute('aria-invalid')).toBeNull();
        fireEvent.click(screen.getByText('创建'));
        await waitFor(() => expect(finish).toHaveBeenCalledWith({ people: ['person'] }));
    });

    it('revalidates submit-only description after an error without showing errors on initial typing', async () => {
        render(<Form><FeedbackFormItem name="description" validateTrigger="onSubmit" rules={[{ required: true, message: '请输入需求描述' }]}><textarea aria-label="描述" /></FeedbackFormItem><button type="submit">创建</button></Form>);
        const input = screen.getByLabelText('描述');
        fireEvent.change(input, { target: { value: 'draft' } });
        fireEvent.change(input, { target: { value: '' } });
        expect(screen.queryByText('请输入需求描述')).toBeNull();
        fireEvent.click(screen.getByText('创建'));
        await screen.findByText('请输入需求描述');
        fireEvent.change(input, { target: { value: '已补充描述' } });
        await waitFor(() => expect(screen.queryByText('请输入需求描述')).toBeNull());
    });

    it('focuses the editor rather than its toolbar when description is invalid', async () => {
        const Editor = () => <div><button type="button">编辑工具</button><div contentEditable role="textbox" aria-label="富文本描述" /></div>;
        const Harness = () => {
            const [form] = Form.useForm();
            return <Form form={form} onFinishFailed={() => form.getFieldInstance('description').focus()}>
                <FeedbackFormItem name="description" rules={[{ required: true, message: '请输入描述' }]}><Editor /></FeedbackFormItem>
                <button type="submit">创建</button>
            </Form>;
        };
        render(<Harness />);
        fireEvent.click(screen.getByText('创建'));
        await screen.findByText('请输入描述');
        expect(document.activeElement).toBe(screen.getByRole('textbox', { name: '富文本描述' }));
    });

    it('places one required marker after the label with an accessible explanation', () => {
        render(<RequiredFieldLabel>主导业务线</RequiredFieldLabel>);
        expect(screen.getAllByText('*')).toHaveLength(1);
        expect(screen.getByText('*').previousSibling?.textContent).toBe('主导业务线');
        expect(screen.getByText('（必填）')).toBeTruthy();
    });
});
