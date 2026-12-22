import { PropertyMembersPreview } from '@/ui/PropertyMembersPreview';
import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
import { PropertyValueTags } from '@/components/properties/PropertyValueTags';
import { CollabChatAction, CollabChatActions } from '@/components/collab-chat/CollabChatAction';
import { COLLAB_CHAT_COPY } from '@/components/collab-chat/collabChatCopy';
import { CascaderOptionLabel } from '@/ui/CascaderOptionViews';
import { PropertyTag } from '@/ui/PropertyTag';
import { propertyPersonName } from '@/ui/propertyPresentation';
import type { ReactNode } from 'react';
import { Alert, Avatar, Button } from '@gate/gate-ui';
import { type FeedbackAttributes, type FeedbackDetail, type FeedbackDraftInput, type FeedbackParticipant, type FeedbackSource } from '@/api/feedbackApi';
import { useAllUsersQuery } from '@/api/requirementApi';
import { getSelectableBusinessTreeCascaderOptions, useBusinessTreeQuery, type BusinessLineCascaderOption } from '@/api/parentBusinessApi';
import { useVisibleTagsQuery } from '@/api/tagApi';
import { SidebarGroup } from '@/views/requirement-lifecycle/RequirementDetailSidebarV5';
import { SidebarFieldRow, sidebarRowInnerClass } from '@/views/requirement-lifecycle/requirementDetailSidebarRowLayout';
import { FEEDBACK_SOURCES, FEEDBACK_CLIENTS, FEEDBACK_TAGS, feedbackOptions, feedbackSiteValues } from './feedbackAttributeChoices';
import { FEEDBACK_USER_INFO_LABELS } from './feedbackUserInfoLabels';
import { EMPTY_FEEDBACK_ATTRIBUTES } from './FeedbackAttributeFields';
import { FeedbackDetailInlineField } from './FeedbackDetailInlineField';
import { feedbackDateTimeDisplay } from './FeedbackDateTimePicker';
import styles from './FeedbackDetail.module.css';
import { feedbackBusinessModules, feedbackModuleSelection } from './feedbackBusinessModules';
import { feedbackStageAssigneeRole } from './feedbackModules';
import { feedbackParticipantsForRole, type FeedbackParticipantField, type FeedbackParticipantRole } from './feedbackParticipants';

function businessLabels(nodes: BusinessLineCascaderOption[]): Array<[string, string]> {
    return nodes.flatMap((node) => [[node.value, node.title ?? node.label] as [string, string], ...businessLabels(node.children ?? [])]);
}

function collaborationOptions(nodes: BusinessLineCascaderOption[], leadBusinessId: string | null): BusinessLineCascaderOption[] {
    return nodes.map((node) => ({ ...node, nonSelectable: node.nonSelectable || node.value === leadBusinessId, children: node.children ? collaborationOptions(node.children, leadBusinessId) : undefined }));
}

function Field({ label, children, title, required }: { label: string; children?: ReactNode; title?: string; required?: boolean }) {
    return <SidebarFieldRow className={styles.sidebarRow}>
        <span className={styles.fieldLabel}>{required ? <span className={styles.required} aria-hidden>* </span> : null}{label}</span>
        <div className={`${sidebarRowInnerClass()} ${styles.fieldValue}`} title={title}>{children ?? <PropertyEmptyValue field={label} readOnly />}</div>
    </SidebarFieldRow>;
}

function Group({ title, children }: { title: string; children: ReactNode }) {
    return <section aria-label={title} className={styles.sidebarGroup}>
        <SidebarGroup title={title}>{children}</SidebarGroup>
    </section>;
}

export function FeedbackDetailSidebar({ detail, disabled, canEditBasics, participantField, onSave }: {
    detail: FeedbackDetail; disabled: boolean; canEditBasics: boolean;
    participantField: (role: FeedbackParticipantRole) => FeedbackParticipantField;
    onSave: (input: FeedbackDraftInput) => Promise<boolean>;
}) {
    const businesses = useBusinessTreeQuery(detail.spaceId, { enabled: Boolean(detail.spaceId) });
    const spaceTree = (businesses.data?.list ?? []).filter((space) => space.id === detail.spaceId);
    const tags = useVisibleTagsQuery(detail.spaceId);
    const users = useAllUsersQuery({ status: 'ACTIVE', spaceId: detail.spaceId });
    const businessTree = getSelectableBusinessTreeCascaderOptions(spaceTree);
    const names = new Map(businessLabels(businessTree));
    const tagNames = new Map((tags.data ?? []).map((tag) => [tag.id, tag.name]));
    const rawAttributes = detail.attributes ?? EMPTY_FEEDBACK_ATTRIBUTES;
    const attributes = {
        ...EMPTY_FEEDBACK_ATTRIBUTES,
        ...rawAttributes,
        collaborationBusinessIds: rawAttributes.collaborationBusinessIds ?? [],
        clientTypes: rawAttributes.clientTypes ?? [],
        tagIds: rawAttributes.tagIds ?? [],
    };
    const modules = feedbackBusinessModules(spaceTree, detail.businessId ?? '');
    const moduleSelection = feedbackModuleSelection(attributes, modules);
    const readOnly = detail.stage === 'closed' || disabled || !canEditBasics;
    const saveAttribute = (patch: Partial<FeedbackAttributes>) => onSave({ expectedVersion: detail.version, attributes: { ...attributes, ...patch } });
    const people = new Map(detail.participants.map((person) => [person.userId, { value: person.userId, label: person.name || person.userId, avatarUrl: person.avatarUrl }]));
    for (const person of users.data ?? []) people.set(person.id, { value: person.id, label: person.username || person.id, avatarUrl: person.avatarUrl || people.get(person.id)?.avatarUrl });
    const resolvePeople = (ids: string[], role: string): FeedbackParticipant[] => ids.map(userId => ({ id: `${role}:${userId}`, roleCode: role, userId, name: people.get(userId)?.label || userId, avatarUrl: people.get(userId)?.avatarUrl ?? undefined }));
    const creator = detail.participants.find((person) => person.userId === detail.createdBy);
    const creatorUser = users.data?.find((person) => person.id === detail.createdBy);
    const creatorName = creator?.name || creatorUser?.username || detail.createdBy;
    const creatorAvatar = creator?.avatarUrl || creatorUser?.avatarUrl;
    const renderPeople = (people: FeedbackParticipant[]) => people.length ? <div className={styles.people}>
        {people.slice(0, 3).map((person) => <span key={person.id}>
            <Avatar size={16} rounded src={person.avatarUrl || null} name={person.name || person.userId} alt={person.name || person.userId} />
        </span>)}
        {people.length > 3 && <span className="property-count">+{people.length - 3}</span>}
    </div> : undefined;
    const businessName = (id: string) => names.get(id) ?? id;
    const businessTag = (id: string) => <PropertyTag variant="mono" tone="brand" className="requirement-business-tag"><CascaderOptionLabel key={id} text={businessName(id)} alwaysShow>{businessName(id).split(' / ').pop()}</CascaderOptionLabel></PropertyTag>;
    const roles = detail.feedbackType === 'suggestion' ? ['TS', 'PD', 'TSCheck', 'PMO', 'WATCHER'] as const : ['TS', 'QC', 'TSCheck', 'PMO', 'WATCHER'] as const;
    const currentRole = feedbackStageAssigneeRole(detail.feedbackType, detail.stage);
    const currentPreview = currentRole && detail.currentStep !== 'acceptance' ? participantField(currentRole).displayedUserIds : undefined;
    const currentAssignees = currentRole && currentPreview
        ? resolvePeople(currentPreview, currentRole)
        : detail.currentAssignees;

    return <div className={styles.sidebar}>
        <Group title="属性">
                <Field label="反馈类型" required>{detail.feedbackType === 'suggestion' ? '建议单' : '问题单'}</Field>
                <Field label="所属站点" required><PropertyValueTags label="所属站点" values={feedbackSiteValues(attributes.site)} readOnly /></Field>
                <FeedbackDetailInlineField label="主导业务线" required value={detail.businessId ?? ''} disabled={readOnly || businesses.isPending || businesses.isError} businessOptions={businessTree} onSave={(businessId) => onSave({ expectedVersion: detail.version, businessId, attributes: { ...attributes, businessModule: '', businessModuleId: undefined, collaborationBusinessIds: attributes.collaborationBusinessIds.filter((id) => id !== businessId) } })} display={detail.businessId ? businessTag(detail.businessId) : undefined} />
                <FeedbackDetailInlineField label="主导业务模块" value={moduleSelection.value} options={moduleSelection.options} disabled={readOnly || !detail.businessId || businesses.isPending || businesses.isError} onSave={(id) => { const module = modules.find((item) => item.id === id); return saveAttribute({ businessModuleId: module?.id, businessModule: module?.name ?? '' }); }} display={attributes.businessModule ? <span className={styles.attributeValue}>{attributes.businessModule}</span> : undefined} />
                <FeedbackDetailInlineField label="协作业务线" multiple value={attributes.collaborationBusinessIds} disabled={readOnly || businesses.isPending || businesses.isError} businessOptions={collaborationOptions(businessTree, detail.businessId)} onSave={(collaborationBusinessIds) => saveAttribute({ collaborationBusinessIds })} display={attributes.collaborationBusinessIds.length ? <PropertyValueTags label="协作业务线" values={attributes.collaborationBusinessIds.map(businessName)} /> : undefined} />
                <FeedbackDetailInlineField label="所属端" required multiple value={attributes.clientTypes} disabled={readOnly} options={feedbackOptions(FEEDBACK_CLIENTS)} onSave={(clientTypes) => saveAttribute({ clientTypes })} display={attributes.clientTypes.length ? <PropertyValueTags label="所属端" values={attributes.clientTypes} /> : undefined} />
                <FeedbackDetailInlineField label="反馈单打标" required value={attributes.tagIds[0] ?? ''} disabled={readOnly} options={feedbackOptions(FEEDBACK_TAGS)} onSave={(tag) => saveAttribute({ tagIds: tag ? [tag] : [] })} display={attributes.tagIds.length ? attributes.tagIds.map((id) => tagNames.get(id) ?? id).join('、') : undefined} />
                <Field label="创建人">{creatorName ? <><Avatar size={16} rounded src={creatorAvatar || null} name={creatorName} alt={creatorName} /><CascaderOptionLabel text={creatorName} alwaysShow className={styles.personName}>{propertyPersonName(creatorName)}</CascaderOptionLabel></> : undefined}</Field>
                <Field label="创建时间">{detail.createdAt ? new Date(detail.createdAt).toLocaleDateString('sv-SE') : undefined}</Field>
                {businesses.isError || tags.isError ? <Alert type="error" title="属性候选加载失败"><Button type="text" size="xxs" onClick={() => { if (businesses.isError) void businesses.refetch(); if (tags.isError) void tags.refetch(); }}>重试加载</Button></Alert> : null}
        </Group>
        {detail.feedbackType === 'suggestion' ? <Group title="反馈来源"><FeedbackDetailInlineField label="反馈来源" required={Boolean(detail.feedbackSource)} value={detail.feedbackSource ?? ''} display={detail.feedbackSource || '未填写'} disabled={readOnly} options={FEEDBACK_SOURCES.map(value => ({ value, label: value }))} onSave={value => onSave({ expectedVersion: detail.version, feedbackSource: value as FeedbackSource })} /></Group> : null}
        <Group title="用户信息">
            {(Object.entries(FEEDBACK_USER_INFO_LABELS) as Array<[keyof typeof FEEDBACK_USER_INFO_LABELS, string]>).map(([key, label]) => <FeedbackDetailInlineField key={key} label={label} dateTime={key === 'occurredAt'} value={detail.userInfo[key] ?? ''} disabled={readOnly} display={(key === 'occurredAt' ? feedbackDateTimeDisplay(detail.userInfo[key] ?? '') : detail.userInfo[key]) || undefined} onSave={(value) => onSave({ expectedVersion: detail.version, userInfo: { [key]: value } })} />)}
        </Group>
        <Group title="参与人员">
            {roles.map((role) => {
                const field = participantField(role);
                const displayed = field.displayedUserIds ? resolvePeople(field.displayedUserIds, role) : feedbackParticipantsForRole(detail, role);
                return <FeedbackDetailInlineField {...field} key={role} label={role === 'WATCHER' ? '关注人' : role === 'TSCheck' ? 'TS Check' : role} ariaLabel={role === 'WATCHER' ? '关注人' : `${role} 参与人`} multiple users
                    disabled={field.disabled || users.isPending || users.isError} options={[...people.values()]}
                    display={renderPeople(displayed)} />;
            })}
            {users.isError ? <Alert type="error" title="用户目录加载失败"><Button type="text" size="xxs" onClick={() => void users.refetch()}>重试加载</Button></Alert> : null}
        </Group>
        {detail.collaborationGroups?.length ? (
            <Group title={COLLAB_CHAT_COPY.title}>
                <CollabChatActions>
                    {detail.collaborationGroups.map((group) => (
                        <CollabChatAction key={group.chatId} icon="group" label={group.name || group.chatId}
                            href={group.chatUrl} tooltip={COLLAB_CHAT_COPY.openChat} truncate />
                    ))}
                </CollabChatActions>
            </Group>
        ) : null}
        {currentAssignees.length ? <Group title="当前处理人"><Field label="处理人"><PropertyMembersPreview readOnly users={currentAssignees.map(person => ({ userId: person.userId, label: person.name || person.userId, avatarUrl: person.avatarUrl }))}>{renderPeople(currentAssignees)}</PropertyMembersPreview></Field></Group> : null}
    </div>;
}
