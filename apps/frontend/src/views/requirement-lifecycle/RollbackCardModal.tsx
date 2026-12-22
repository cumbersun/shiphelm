import { useEffect, useState } from 'react';
import {
    Button as GateButton,
    Select as GateSelect,
    Textarea as GateTextarea,
} from '@gate/gate-ui';
import { Dialog, Tag as CodriveTag } from '@/ui';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import type { RollbackReason } from '@/api/requirementApi';

// ─── Rollback modal ───────────────────────────────────────────────────────────

const ROLLBACK_REASON_OPTIONS: Array<{ value: RollbackReason; label: string }> = [
  { value: 'REQUIREMENT_CHANGE', label: '需求变更' },
  { value: 'MISTAKE', label: '误操作' },
  { value: 'OTHER', label: '其他' },
];

const ROLLBACK_MODAL_Z_INDEX = APP_OVERLAY_Z_INDEX.requirementDetailModal;

function RollbackNotice({
  tone,
  children,
}: {
  tone: 'warning' | 'success' | 'error';
  children: string;
}) {
  const toneClass = tone === 'warning'
    ? 'border-[color-mix(in_srgb,var(--app-warning)_45%,var(--app-border))] bg-[color-mix(in_srgb,var(--app-warning)_10%,transparent)] text-[var(--app-warning)]'
    : tone === 'success'
      ? 'border-[color-mix(in_srgb,var(--app-success)_35%,var(--app-border))] bg-[color-mix(in_srgb,var(--app-success)_10%,transparent)] text-[var(--app-success,#16a34a)]'
      : 'border-[color-mix(in_srgb,var(--app-danger)_45%,var(--app-border))] bg-[color-mix(in_srgb,var(--app-danger)_10%,transparent)] text-[var(--app-danger)]';
  return (
    <div className={`rounded-lg border border-solid px-3 py-2 text-[12px] leading-5 ${toneClass}`}>
      {children}
    </div>
  );
}

export interface RollbackCardModalProps {
  open: boolean;
  cardTitle: string;
  /** Downstream done-card IDs + titles for Case B display */
  downstreamDoneCards: Array<{ id: string; title: string; phaseName?: string }>;
  submitting: boolean;
  onConfirm: (reason: RollbackReason, reasonDetail: string) => void;
  onCancel: () => void;
}

export function RollbackCardModal({
  open,
  cardTitle: _cardTitle,
  downstreamDoneCards,
  submitting,
  onConfirm,
  onCancel,
}: RollbackCardModalProps) {
  const [reason, setReason] = useState<RollbackReason | null>(null);
  const [reasonDetail, setReasonDetail] = useState('');

  const detailLabel = reason === 'REQUIREMENT_CHANGE' ? '需求变更内容' : reason === 'OTHER' ? '其他原因' : '详细说明';
  const canConfirm = reason !== null;
  const isCaseB = downstreamDoneCards.length > 0;

  useEffect(() => {
    if (!open) {
      setReason(null);
      setReasonDetail('');
    }
  }, [open]);

  function handleOk() {
    if (!canConfirm || reason === null) return;
    onConfirm(reason, reasonDetail.trim());
  }

  function handleClose() {
    if (submitting) return;
    setReason(null);
    setReasonDetail('');
    onCancel();
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(nextOpen) => {
        if (!nextOpen) handleClose();
      }}
    >
      <Dialog.Content
        type="md"
        title="回滚卡片"
        withCloseButton
        zIndex={ROLLBACK_MODAL_Z_INDEX}
        closeOnClickOutside={!submitting}
        closeOnEscape={!submitting}
        styles={{
          overlay: { background: 'var(--color-bg-mask,rgba(0,0,0,0.5))' },
          content: {
            width: 480,
            maxWidth: 'calc(100vw - 32px)',
            flex: '0 1 auto',
            borderRadius: 12,
            background: 'var(--color-layer-1,var(--app-surface))',
          },
          header: {
            padding: '20px 20px 0',
            background: 'var(--color-layer-1,var(--app-surface))',
          },
          title: {
            margin: 0,
            fontSize: 16,
            lineHeight: 1.3,
            fontWeight: 600,
          },
          body: { padding: 0 },
        }}
      >
        <Dialog.Body className="flex flex-col gap-4 px-5 pb-2 pt-4">
          {isCaseB ? (
            <RollbackNotice tone="warning">
              后续存在已完成的卡片，回滚将影响以下卡片，请确认。
            </RollbackNotice>
          ) : (
            <RollbackNotice tone="success">
              后续流程无已完成卡片，可直接回滚，不影响其他卡片。
            </RollbackNotice>
          )}

          <div className="flex flex-col gap-3">
            <label className="flex flex-col gap-1.5">
              <span className="text-[12px] text-[var(--color-text-text-primary,var(--app-text))]">
                回滚原因 <span className="text-[var(--app-danger)]">*</span>
              </span>
              <GateSelect
                data={ROLLBACK_REASON_OPTIONS}
                value={reason}
                placeholder="请选择原因"
                allowDeselect={false}
                withinPortal
                zIndex={ROLLBACK_MODAL_Z_INDEX + 10}
                className="w-full"
                classNames={{
                  wrapper: '!w-full',
                  input: '!h-9 !w-full !rounded-[8px] !border-0 !bg-[var(--color-cmpt-input,var(--app-surface-alt))] !px-3 !text-[13px] !font-medium !text-[var(--color-text-text-primary,var(--app-text))]',
                }}
                onChange={(value: RollbackReason | null) => {
                  setReason(value);
                  setReasonDetail('');
                }}
              />
            </label>

            {reason !== null ? (
              <label className="flex flex-col gap-1.5">
                <span className="text-[12px] text-[var(--color-text-text-primary,var(--app-text))]">{detailLabel}</span>
                <GateTextarea
                  value={reasonDetail}
                  placeholder="可填写详细说明..."
                  maxLength={500}
                  rows={3}
                  resize="none"
                  className="w-full"
                  style={{
                    minHeight: 88,
                    borderRadius: 8,
                    background: 'var(--color-cmpt-input,var(--app-surface-alt))',
                  }}
                  onChange={(event) => setReasonDetail(event.currentTarget.value)}
                />
              </label>
            ) : null}
          </div>

          {isCaseB ? (
            <div className="flex flex-col gap-2">
              <div className="text-[12px] font-medium text-[var(--color-text-text-primary,var(--app-text))]">
                受影响的已完成卡片（将变为&quot;进行中&quot;并被标记）
              </div>
              <div className="divide-y divide-[var(--app-border)] rounded-lg border border-solid border-[var(--app-border)]">
                {downstreamDoneCards.map((c) => (
                  <div key={c.id} className="flex items-center justify-between gap-2 px-3 py-2">
                    <span className="min-w-0 truncate text-[12px] text-[var(--color-text-text-primary,var(--app-text))]">
                      {c.phaseName ? (
                        <>
                          <span className="text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{c.phaseName} · </span>
                          {c.title}
                        </>
                      ) : c.title}
                    </span>
                    <CodriveTag variant="status" tone="success" className="shrink-0 text-[10px]">
                      已完成
                    </CodriveTag>
                  </div>
                ))}
              </div>
              <RollbackNotice tone="error">
                受影响卡片将被系统标记「依赖文档有变更，待重新评估后提交」，需人工确认后才可恢复正常。
              </RollbackNotice>
            </div>
          ) : null}
        </Dialog.Body>
        <Dialog.Footer className="flex w-full shrink-0 items-center justify-end gap-3 bg-[var(--color-layer-1,var(--app-surface))] px-5 pb-5 pt-3">
          <GateButton
            type="secondary"
            size="md"
            h={40}
            radius={99}
            disabled={submitting}
            onClick={handleClose}
          >
            取消
          </GateButton>
          <GateButton
            type={isCaseB ? 'red' : 'primary'}
            size="md"
            h={40}
            radius={99}
            disabled={!canConfirm}
            loading={submitting}
            onClick={handleOk}
          >
            确认回滚
          </GateButton>
        </Dialog.Footer>
      </Dialog.Content>
    </Dialog>
  );
}
