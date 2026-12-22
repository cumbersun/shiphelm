import type { ButtonHTMLAttributes } from 'react';
import { Tooltip } from '@gate/gate-ui';
import { InlineLoading } from '@/ui/InlineLoading';
import { REQUIREMENT_ATTACHMENT_MAX_COUNT } from '@/api/attachmentApi';
import { REQUIREMENT_ATTACHMENT_MAX_SIZE_BYTES, REQUIREMENT_ATTACHMENT_SUPPORTED_DESCRIPTION } from './requirementAttachmentModel';
import './requirementDescriptionAttachments.css';

function PaperclipIcon() {
    return (
        <svg width="20" height="20" viewBox="0 0 20 20" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden>
            <path
                d="M13.7584 1.7549C14.6413 1.79701 15.6364 2.11205 16.3691 2.84458C17.019 3.49453 17.3399 4.3881 17.4042 5.20135C17.4659 5.98133 17.301 6.87421 16.7369 7.44908L16.7377 7.44989L9.62348 14.9198C9.61929 14.9242 9.61476 14.9285 9.61046 14.9328C8.18987 16.3534 6.37147 15.8352 5.63423 14.8522C4.87186 13.8353 5.14624 12.2957 6.05985 11.3822L11.7516 5.69045L12.812 6.75165L7.12023 12.4426C6.61081 12.9519 6.61715 13.6631 6.83459 13.953C7.07724 14.2762 7.83294 14.5843 8.5452 13.8765L15.6513 6.41555L15.6643 6.40171C15.8013 6.26453 15.954 5.88522 15.9093 5.31936C15.8667 4.78075 15.6539 4.25109 15.3087 3.90578C14.9033 3.50035 14.2978 3.28221 13.6868 3.25311C13.042 3.2224 12.5999 3.40591 12.4563 3.54934L5.34207 10.6644C5.32605 10.6804 5.30902 10.6955 5.29162 10.71C5.05393 10.9081 4.51106 11.5812 4.24018 12.4841C3.98049 13.3499 3.98407 14.3724 4.71056 15.3893C5.23918 16.1293 6.10531 16.5805 7.02908 16.7224C7.94654 16.8632 8.79548 16.6803 9.30692 16.3163L15.6643 9.95966L16.1949 10.4894L16.7247 11.02L10.3217 17.423C10.2967 17.4481 10.2695 17.4718 10.2412 17.493C9.32564 18.1794 8.0182 18.3917 6.80203 18.2051C5.57154 18.0162 4.30327 17.4002 3.48986 16.2617C2.43759 14.7888 2.44104 13.2619 2.80382 12.0528C3.14295 10.9225 3.80898 10.0203 4.28087 9.60321L11.3959 2.48895C11.9639 1.92112 12.9094 1.71447 13.7584 1.7549Z"
                fill="currentColor"
            />
        </svg>
    );
}


/** 新建和详情共用入口；文件暂存或即时上传由调用方负责。 */
export function RequirementAttachmentUploadButton({
    atLimit = false,
    uploading = false,
    deferred = false,
    disabled,
    ...buttonProps
}: ButtonHTMLAttributes<HTMLButtonElement> & {
    atLimit?: boolean;
    uploading?: boolean;
    deferred?: boolean;
}) {
    return <Tooltip zIndex={1300} multiline w={320} events={{ hover: true, focus: true, touch: false }} label={
        <div>
            <div>{atLimit ? `已达 ${REQUIREMENT_ATTACHMENT_MAX_COUNT} 个附件上限，请先移除附件` : uploading ? '正在上传附件…' : '上传附件'}</div>
            <div>支持：{REQUIREMENT_ATTACHMENT_SUPPORTED_DESCRIPTION}</div>
            <div>单个文件不超过 {REQUIREMENT_ATTACHMENT_MAX_SIZE_BYTES / 1024 / 1024} MiB，最多 {REQUIREMENT_ATTACHMENT_MAX_COUNT} 个，可多选。</div>
            {deferred && <div>所选文件将在创建需求后上传。</div>}
        </div>
    }>
        <button {...buttonProps} type="button" className="requirement-description-upload"
            aria-label="上传附件" disabled={disabled || atLimit || uploading} aria-busy={uploading || undefined}>
            <span className="requirement-description-upload-icon" aria-hidden="true">
                {uploading ? <InlineLoading /> : <PaperclipIcon />}
            </span>
            <span>{uploading ? '正在上传…' : '上传附件'}</span>
        </button>
    </Tooltip>;
}
