import { useRef } from 'react';
import { Dialog } from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
export function DiscardChangesDialog({
    open,
    onContinue,
    onDiscard,
}: {
    open: boolean;
    onContinue: () => void;
    onDiscard: () => void;
}) {
    const continueRef = useRef<HTMLButtonElement>(null);
    return (
        <Dialog
            open={open}
            nested
            initialFocusRef={continueRef}
            onOpenChange={(value) => {
                if (!value) onContinue();
            }}
            title="放弃未保存的修改？"
            description="已填写的内容尚未保存。继续填写可保留当前内容。"
            dismissOnOutside={false}
        >
            <div className="flex justify-end gap-2">
                <Button
                    ref={continueRef}
                    variant="secondary"
                    onClick={onContinue}
                >
                    继续填写
                </Button>
                <Button variant="destructive" onClick={onDiscard}>
                    放弃修改
                </Button>
            </div>
        </Dialog>
    );
}
