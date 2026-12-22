import { useEffect, useState } from 'react';
import { InlineLoading } from '@/ui';
import type { Message } from './session';

export function SendStatus({ message, retry }: { message: Message; retry?: () => void }) {
    const [slow, setSlow] = useState(false);
    useEffect(() => {
        setSlow(false);
        if (message.delivery !== 'sending') return;
        const timer = setTimeout(() => setSlow(true), Math.max(0, 5000 - (Date.now() - (message.deliveryStartedAt ?? Date.now()))));
        return () => clearTimeout(timer);
    }, [message.id, message.delivery, message.deliveryStartedAt]);
    const waiting = message.delivery === 'sending' || message.delivery === 'checking';
    const label = message.delivery === 'checking' ? '正在确认发送结果，请勿重复发送' : message.delivery === 'unknown' ? '发送结果尚未确认，草稿已保留' : message.delivery === 'failed' ? `发送失败，草稿已保留：${message.deliveryError || '请稍后重试'}` : slow ? '提交耗时较长，请稍候' : '正在发送';
    return <div className="cli-send-status" role="status">{waiting && <InlineLoading />}<span>{label}</span>{message.delivery === 'unknown' && retry && <button type="button" onClick={retry}>确认并重试</button>}</div>;
}
