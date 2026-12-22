import { fireEvent, render, screen } from '@testing-library/react';
import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';

import { FileUpload, type FileUploadItem } from './FileUpload';

function ControlledFileUpload(props: Omit<React.ComponentProps<typeof FileUpload>, 'value' | 'onChange'> & {
    initialValue?: FileUploadItem[];
}) {
    const { initialValue = [], ...rest } = props;
    const [value, setValue] = useState(initialValue);
    return <FileUpload value={value} onChange={setValue} {...rest} />;
}

describe('FileUpload', () => {
    it('renders dropzone and accepts files from input', () => {
        const onFileAccepted = vi.fn();
        render(
            <ControlledFileUpload
                title="点击或拖拽上传"
                description="支持图片"
                onFileAccepted={onFileAccepted}
            />,
        );

        expect(screen.getByText('点击或拖拽上传')).toBeTruthy();
        expect(screen.getByText('支持图片')).toBeTruthy();

        const input = document.querySelector('input[type="file"]') as HTMLInputElement;
        const file = new File(['hello'], 'demo.txt', { type: 'text/plain' });
        fireEvent.change(input, { target: { files: [file] } });

        expect(screen.getByText('demo.txt')).toBeTruthy();
        expect(screen.getByText('demo.txt').closest('li')?.className).toContain('justify-start');
        expect(screen.getByText('demo.txt').closest('li')?.className).toContain('text-left');
        expect(onFileAccepted).toHaveBeenCalledWith(file);
    });

    it('rejects invalid files via validateFile', () => {
        const onValidationError = vi.fn();
        render(
            <ControlledFileUpload
                validateFile={() => '格式不支持'}
                onValidationError={onValidationError}
            />,
        );

        const input = document.querySelector('input[type="file"]') as HTMLInputElement;
        const file = new File(['hello'], 'demo.exe', { type: 'application/octet-stream' });
        fireEvent.change(input, { target: { files: [file] } });

        expect(screen.queryByText('demo.exe')).toBeNull();
        expect(onValidationError).toHaveBeenCalledWith(file, '格式不支持');
    });

    it('removes selected files', () => {
        render(
            <ControlledFileUpload
                initialValue={[{ id: '1', file: new File(['hello'], 'demo.txt', { type: 'text/plain' }) }]}
            />,
        );

        fireEvent.click(screen.getByRole('button', { name: '移除 demo.txt' }));
        expect(screen.queryByText('demo.txt')).toBeNull();
    });

    it('renders compact attachment capsules above the upload trigger', () => {
        render(
            <ControlledFileUpload
                compact
                initialValue={[{ id: '1', file: new File(['hello'], 'demo.txt', { type: 'text/plain' }) }]}
            />,
        );

        const fileName = screen.getByText('demo.txt');
        const uploadLabel = fileName.closest('div')?.querySelector('label');
        expect(uploadLabel).toBeTruthy();
        expect(fileName.compareDocumentPosition(uploadLabel!)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
    });
});
