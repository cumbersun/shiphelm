import { Alert, Button, Input } from '@gate/gate-ui';
import { useEffect, useId, useRef, useState } from 'react';
import { Dialog } from '@/ui/Dialog';
import { FeedbackDateTimePicker } from './FeedbackDateTimePicker';

type FeedbackSuspensionDialogProps = {
    busy: boolean;
    fieldErrors: Record<string, string>;
    conflictMessage?: string;
    onReviewLatest: () => void;
    onCancel: () => void;
    onConfirm: (reason: string, followUpAt: string, reportFailure: (message: string) => void) => void;
};

export function FeedbackSuspensionDialog({ busy, fieldErrors, conflictMessage, onReviewLatest, onCancel, onConfirm }: FeedbackSuspensionDialogProps) {
    const reasonId = useId();
    const followUpId = useId();
    const [reason, setReason] = useState('');
    const [followUpAt, setFollowUpAt] = useState('');
    const [calendarOpen, setCalendarOpen] = useState(false);
    const [submitted, setSubmitted] = useState(false);
    const [submissionError, setSubmissionError] = useState('');
    const followUpField = useRef<HTMLDivElement>(null);
    const restoreFollowUpFocus = useRef(false);
    const disabled = busy || Boolean(conflictMessage);
    const followUpDate = new Date(followUpAt.replace(' ', 'T'));
    const validFollowUp = !Number.isNaN(followUpDate.getTime());
    const reasonError = submitted ? (reason.trim() ? fieldErrors.suspendReason : '请填写挂起原因') : undefined;
    const followUpError = submitted ? (validFollowUp ? fieldErrors.nextFollowUpAt : '请选择下次跟进时间') : undefined;

    useEffect(() => {
        if (disabled) setCalendarOpen(false);
    }, [disabled]);

    useEffect(() => {
        if (calendarOpen || !restoreFollowUpFocus.current) return;
        restoreFollowUpFocus.current = false;
        followUpField.current?.querySelector('button')?.focus();
    }, [calendarOpen]);

    const closeCalendar = (restoreFocus = false) => {
        restoreFollowUpFocus.current ||= restoreFocus;
        setCalendarOpen(false);
    };

    const confirm = () => {
        if (disabled || calendarOpen) return;
        setSubmitted(true);
        setSubmissionError('');
        if (!reason.trim() || !validFollowUp) return;
        onConfirm(reason.trim(), followUpDate.toISOString(), setSubmissionError);
    };

    return <Dialog open onOpenChange={(open) => { if (!open && !busy) onCancel(); }}>
        <Dialog.Content title="挂起反馈" type="xs" zIndex={1200} data-command-palette-blocking="true"
            withCloseButton={!busy} closeOnClickOutside={false} closeOnEscape={!busy && !calendarOpen}
            styles={{ content: { width: 420, maxWidth: 'calc(100vw - 32px)', flex: '0 1 420px' } }}>
            <Dialog.Body className="flex flex-col gap-4 text-[13px]">
                {conflictMessage ? <Alert type="warning" title={conflictMessage}>
                    <Button type="secondary" size="sm" onClick={onReviewLatest}>核对最新版本</Button>
                </Alert> : null}
                {submissionError && !fieldErrors.suspendReason && !fieldErrors.nextFollowUpAt ? <p role="alert" className="m-0 text-[var(--color-text-error)]">{submissionError}</p> : null}
                <div className="flex flex-col gap-2">
                    <label htmlFor={reasonId}>挂起原因 <span aria-hidden="true" className="text-[var(--color-text-error)]">*</span></label>
                    <Input id={reasonId} data-autofocus size="sm" aria-required="true" aria-invalid={Boolean(reasonError)}
                        aria-describedby={reasonError ? `${reasonId}-error` : undefined} error={Boolean(reasonError)}
                        placeholder="填写挂起原因" value={reason} onChange={(event) => setReason(event.currentTarget.value)} disabled={disabled} />
                    {reasonError ? <p id={`${reasonId}-error`} role="alert" className="m-0 text-[var(--color-text-error)]">{reasonError}</p> : null}
                </div>
                <div ref={followUpField} className="flex flex-col gap-2">
                    <span>下次跟进时间 <span aria-hidden="true" className="text-[var(--color-text-error)]">*</span></span>
                    {calendarOpen ? <FeedbackDateTimePicker label="下次跟进时间" value={followUpAt} disabled={disabled} autoFocusCalendar
                        onChange={(value) => { setFollowUpAt(value); closeCalendar(true); }} onDismiss={closeCalendar} />
                        : <Button type="secondary" size="sm" className="w-fit" aria-label={followUpAt ? `下次跟进时间：${followUpAt}` : '下次跟进时间'}
                            aria-invalid={Boolean(followUpError)} aria-describedby={followUpError ? `${followUpId}-error` : undefined}
                            disabled={disabled} onClick={() => setCalendarOpen(true)}>{followUpAt || '选择日期时间'}</Button>}
                    {followUpError ? <p id={`${followUpId}-error`} role="alert" className="m-0 text-[var(--color-text-error)]">{followUpError}</p> : null}
                </div>
            </Dialog.Body>
            <Dialog.Footer className="flex justify-end gap-2">
                <Button type="secondary" size="sm" disabled={busy} onClick={onCancel}>取消</Button>
                <Button type="primary" size="sm" loading={busy} disabled={disabled || calendarOpen} onClick={confirm}>确认挂起</Button>
            </Dialog.Footer>
        </Dialog.Content>
    </Dialog>;
}
