import { copyDetailNumber } from '../DetailNumberCopy';
import { DetailHeaderActions } from '@/ui/DetailHeaderActions';

type Props = {
    fullscreen: boolean;
    requirementNo?: string;
    onCopyLink: () => void;
    onToggleFullscreen?: () => void;
    onClose: () => void;
};

export function WorkItemDrawerActions({ fullscreen, onCopyLink, onToggleFullscreen, onClose, requirementNo }: Props) {
    return <DetailHeaderActions
        numberCopy={requirementNo ? { label: '复制需求编号', onClick: () => copyDetailNumber(requirementNo) } : undefined}
        copy={{ label: '复制任务链接', onClick: onCopyLink }}
        fullscreen={onToggleFullscreen ? { expanded: fullscreen, onToggle: onToggleFullscreen } : undefined}
        close={{ label: '关闭任务详情', onClick: onClose }}
    />;
}
