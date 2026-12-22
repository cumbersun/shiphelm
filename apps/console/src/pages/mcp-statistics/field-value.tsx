import { Badge } from '@/components/ui/badge';
import { OptionLabel, type Option } from '@/components/ui/option-label';
import { PersonLabel } from '@/components/ui/user-avatar';
import {
    IconAlertCircle, IconArchive, IconArrowUpRight, IconCheck, IconCircleCheck, IconCircleX,
    IconClock, IconDeviceDesktop, IconEye, IconEyeOff, IconPencil, IconPlus, IconTrash,
} from '@/components/ui/icons';
import { display, type Row } from './data';

const outcomes: Option[] = [
    { value: 'success', label: '成功', icon: IconCircleCheck, iconTone: 'green' },
    { value: 'failed', label: '失败', icon: IconCircleX, iconTone: 'red' },
    { value: 'pending', label: '待确认／补充', icon: IconClock, iconTone: 'amber' },
    { value: 'unknown', label: '未知', icon: IconAlertCircle, iconTone: 'slate' },
];
const actions: Option[] = [
    { value: 'read', label: '读取', icon: IconEye, iconTone: 'blue' },
    { value: 'write', label: '写入', icon: IconPencil, iconTone: 'violet' },
    { value: 'create', label: '创建', icon: IconPlus, iconTone: 'green' },
    { value: 'edit', label: '编辑', icon: IconPencil, iconTone: 'blue' },
    { value: 'delete', label: '删除', icon: IconTrash, iconTone: 'red' },
    { value: 'archive', label: '归档', icon: IconArchive, iconTone: 'slate' },
    { value: 'transition', label: '流转', icon: IconArrowUpRight, iconTone: 'violet' },
];
const useStates: Option[] = [
    { value: 'used', label: '已使用', icon: IconCheck, iconTone: 'green' },
    { value: 'unused', label: '未使用', icon: IconEyeOff, iconTone: 'slate' },
    { value: 'unobserved', label: '暂无调用记录', icon: IconClock, iconTone: 'slate' },
];

const errorReasons: Record<string, string> = {
    PLATFORM_5XX: '平台服务异常', PLATFORM_4XX: '平台拒绝了请求',
    VALIDATION_FAILED: '参数校验失败', INVALID_ARGUMENTS: '调用参数无效',
    PERMISSION_DENIED: '缺少操作权限', FORBIDDEN: '禁止访问', AUTH_REQUIRED: '需要身份认证',
    OBJECT_NOT_FOUND: '业务对象不存在', CASE_NOT_FOUND: '用例记录不存在',
    ACTION_NOT_FOUND: '操作记录不存在', NOT_A_REVIEW_WORK_ITEM: '工作项不属于评审类型',
    TOOL_ERROR: '工具执行出错', PROTOCOL_ERROR: 'MCP 协议错误', DISCONNECTED: '连接已断开',
    USER_NOT_FOUND: '找不到用户', MCP_SERVICE_UNAUTHORIZED: 'MCP 服务认证失败',
    OBJECT_NOT_FOUND_OR_FORBIDDEN: '对象不存在或无权访问', TARGET_NOT_FOUND: '找不到目标对象',
    NODE_NOT_FOUND: '找不到节点', PROJECT_NOT_FOUND: '找不到项目', SPACE_NOT_FOUND: '找不到空间',
    ENTITY_AMBIGUOUS: '匹配到多个对象', PRECONDITION_FAILED: '操作条件尚未满足',
    OBJECT_VERSION_CONFLICT: '对象已被更新', VERSION_CONFLICT: '版本冲突',
    BUSINESS_RULE_BLOCKED: '业务规则限制了此次操作', AUDIT_WRITE_FAILED: '审计记录保存失败',
    DELIVERY_STATUS_UNKNOWN: '无法确认是否已送达', INTEGRATION_FAILED: '对接服务调用失败',
    BACKEND_UNAVAILABLE: '后端服务不可用', MCP_TIMEOUT: 'MCP 调用超时',
    REQUEST_CANCELLED: '请求已取消', RESPONSE_TOO_LARGE: '返回内容过大',
    CURSOR_INVALID: '分页位置无效', CURSOR_EXPIRED: '分页位置已过期',
    SEARCH_NOT_READY: '搜索尚未就绪', SEARCH_CURSOR_INVALID: '搜索分页位置无效',
    SEARCH_CURSOR_EXPIRED: '搜索分页位置已过期', EVIDENCE_INVALID: '引用内容无效',
    EVIDENCE_EXPIRED: '引用已过期', STALE_EVIDENCE: '引用的内容已更新',
    RANGE_INVALID: '读取范围无效', CONTENT_UNSUPPORTED: '不支持此内容类型',
    DOWNLOAD_TRANSPORT_UNSUPPORTED: '不支持此下载方式', SOURCE_UNAVAILABLE: '数据源不可用',
    INTERNAL_ERROR: '服务内部出错', HTTP_401: '身份认证失败', HTTP_403: '无权访问',
    HTTP_404: '找不到请求的资源', HTTP_429: '请求过于频繁', HTTP_503: '服务暂不可用',
    CONFIRM_REQUIRED: '需要确认', TIMEOUT: '请求超时', RATE_LIMITED: '请求过于频繁',
};

export function FieldValue({ view, field, row }: { view: string; field: string; row: Row }) {
    if (field === 'use_state') {
        const state = Number(row.calls) > 0 ? 'used' : row.complete === true ? 'unused' : 'unobserved';
        return <OptionLabel options={useStates} value={state} />;
    }
    const text = display(row, field);
    if (text === '—') return <span className="text-muted-foreground">{text}</span>;
    const value = String(row[field]);
    if (field === 'actor' || (field === 'name' && ['users', 'active', 'actors', 'primary-users'].includes(view))) {
        return <PersonLabel name={value} avatarUrl={typeof row.avatar_url === 'string' ? row.avatar_url : undefined} />;
    }
    if (field === 'client_kind' || (field === 'name' && view === 'clients')) {
        return <Badge><span className="stat-client-tag"><IconDeviceDesktop aria-hidden="true" />{text}</span></Badge>;
    }
    if (field === 'outcome') return <OptionLabel options={outcomes} value={value} />;
    if (field === 'operation' || field === 'access_kind') return <OptionLabel options={actions} value={value} fallback={text} />;
    if (field === 'error_code') {
        const reason = errorReasons[value] ?? (/^HTTP_\d{3}$/.test(value) ? 'HTTP 请求异常' : '未收录的错误类型');
        return <span className="stat-error-reason">{reason} <code>{value}</code></span>;
    }
    return <>{text}</>;
}
