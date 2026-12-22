import { useRef, useState } from 'react';
import { Tooltip } from '@gate/gate-ui';
import { IconBellRinging } from '@/ui/icons';
import { showErrorToast } from '@/utils/errorToast';
import './TaskRemindButton.css';

const URGE_COOLDOWN_MS = 400;

export function TaskRemindButton({
    reminded = false,
    pending = false,
    onUrge,
}: {
    reminded?: boolean;
    pending?: boolean;
    onUrge: () => Promise<void> | void;
}) {
    const [shaking, setShaking] = useState(false);
    const label = reminded ? '已催办，再催一下' : '催一下';
    const lock = useRef(false);

    const urge = async () => {
        if (lock.current || pending) return;
        lock.current = true;
        setShaking(false);
        try {
            await onUrge();
            setShaking(true);
        } catch (error) {
            showErrorToast(error, '通知任务负责人失败');
        } finally {
            window.setTimeout(() => {
                lock.current = false;
            }, URGE_COOLDOWN_MS);
        }
    };

    return (
        <Tooltip label={label}>
            <button
                type="button"
                className={`task-remind-btn requirement-task-remind${reminded ? ' is-reminded' : ''}${shaking ? ' is-shaking' : ''}`}
                aria-label={label}
                data-task-row-exclude=""
                onClick={(event) => {
                    event.preventDefault();
                    event.stopPropagation();
                    void urge();
                }}
                onAnimationEnd={() => setShaking(false)}
            >
                <IconBellRinging size={14} stroke={1.5} aria-hidden="true" />
            </button>
        </Tooltip>
    );
}
