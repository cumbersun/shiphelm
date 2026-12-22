/** 文件夹归属不可更换；二级目录始终继承根目录授权。 */
import { useId, useState } from 'react';
import { Button, Input, Modal, Select } from '@gate/gate-ui';
import { CascaderSelect, type CascaderOption } from '@/ui/CascaderSelect';
import { EmptyState } from '@/ui/EmptyState';
import { IconChevronDown } from '@/ui/icons';
import { PROPERTY_OPTION_CLASS, PROPERTY_SEARCH_CLASS } from '@/ui/propertyPresentation';
import { useDropdownEscape } from '@/hooks/useDropdownEscape';
import { ViewFieldHelp } from './ViewFieldHelp';
import type { ViewFolder, ViewManagementCatalog } from '@/api/queryViewManagementApi';
import styles from './ViewManagementPage.module.css';

const folderSelectStyles = { input: styles.fieldInput, dropdown: PROPERTY_SEARCH_CLASS, option: PROPERTY_OPTION_CLASS };
const folderSelectArrow = <IconChevronDown size={14} stroke={1.5} aria-hidden />;

export type ViewFolderGrants = { scope: 'space' | 'personal'; readUserIds?: string[]; writeUserIds?: string[] };
export function ViewFolderDialog({ catalog, parent, folder, scope = 'space', submitting, onClose, onCreate }: {
    catalog: ViewManagementCatalog; parent?: ViewFolder; folder?: ViewFolder; scope?: 'space' | 'personal'; submitting: boolean; onClose: () => void;
    onCreate: (businessId: string, name: string, parentId?: string, grants?: ViewFolderGrants) => void;
}) {
    const [dropdown, setDropdown] = useState<'scope' | 'parent' | 'business'>();
    useDropdownEscape(Boolean(dropdown), () => setDropdown(undefined));
    const child = Boolean(folder?.parentId || parent);
    const canCreateSpace = catalog.canCreateRoot || (child && catalog.canCreateSpaceView === true);
    const [newScope, setNewScope] = useState(parent?.scope ?? (parent ? 'space' : scope));
    const ownership = folder ? folder.scope ?? 'space' : newScope === 'space' && !canCreateSpace ? 'personal' : newScope;
    const [name, setName] = useState(folder?.name ?? '');
    const [businessId, setBusinessId] = useState(folder?.businessId ?? '');
    const [parentId, setParentId] = useState(folder?.parentId ?? parent?.id ?? '');
    const selectedParent = catalog.folders.find(item => item.id === parentId);
    const inheritedRoot = child ? selectedParent : undefined;
    const roots = catalog.folders.filter(item => !item.parentId && (folder ? item.canMaintain : (item.canCreateChild ?? item.canMaintain)) && (item.scope ?? 'space') === ownership && (!folder || ownership !== 'personal' || item.ownerId === folder.ownerId));
    function changeOwnership(value: string | null) {
        if (submitting || (value !== 'personal' && !(value === 'space' && canCreateSpace))) return;
        setNewScope(value);
        if (child) {
            const root = catalog.folders.find(item => !item.parentId && (item.canCreateChild ?? item.canMaintain) && (item.scope ?? 'space') === value);
            setParentId(root?.id ?? '');
        }
    }
    const spaceRoot = ownership === 'space' && !child;
    const businesses = catalog.businesses.filter(business => !catalog.folders.some(item => (item.scope ?? 'space') === 'space' && !item.parentId && item.businessId === business.id && item.id !== folder?.id));
    const availableIds = new Set(businesses.map(business => business.id));
    const businessChildren = new Map<string, CascaderOption[]>();
    for (const business of businesses) {
        if (!business.parentId) continue;
        const children = businessChildren.get(business.parentId) ?? [];
        children.push({ value: business.id, label: business.name });
        businessChildren.set(business.parentId, children);
    }
    const businessOptions: CascaderOption[] = catalog.businesses.filter(business => !business.parentId).map(business => ({
        value: business.id,
        label: business.name,
        nonSelectable: !availableIds.has(business.id),
        children: businessChildren.has(business.id) ? [
            ...(availableIds.has(business.id) ? [{ value: business.id, label: '仅选择此一级' }] : []),
            ...businessChildren.get(business.id)!,
        ] : undefined,
    })).filter(option => !option.nonSelectable || option.children?.length);
    const selectedBusiness = businesses.find(business => business.id === businessId);
    const folderName = spaceRoot ? selectedBusiness?.name ?? '' : name.trim();
    const formId = useId();
    const valid = folderName && (!child || (selectedParent && roots.some(item => item.id === selectedParent.id))) && (Boolean(folder) || ownership === 'personal' || child || catalog.canCreateRoot);
    return <Modal opened title={folder ? '编辑文件夹' : child ? '新建二级文件夹' : `新建${ownership === 'personal' ? '个人' : '空间'}文件夹`} onClose={() => { if (!submitting) onClose(); }} closeOnClickOutside={!submitting} closeOnEscape={!submitting && !dropdown} type="sm" classNames={{
        content: `${styles.formContent} ${styles.folderForm}`,
        header: styles.formHeader,
        title: styles.formTitle,
        close: styles.dialogClose,
        body: styles.formBody,
    }}>
        <form id={formId} className={styles.formScroll} onSubmit={event => {
            event.preventDefault();
            if (submitting || !valid) return;
            onCreate(ownership === 'personal' ? '' : selectedParent?.businessId ?? businessId, folderName, parentId || undefined,
                { scope: ownership, ...(!child && ownership === 'personal' ? { readUserIds: folder?.readUserIds ?? [], writeUserIds: folder?.writeUserIds ?? [] } : {}) });
        }}>
            <div className="flex flex-col gap-5 text-[13px]">
                {!folder ? <div className="flex flex-col gap-2"><div className="flex items-center gap-1"><label>文件夹归属</label><ViewFieldHelp label="文件夹归属">个人文件夹默认仅创建者可见，视图的可见范围在视图中单独设置。空间文件夹对当前空间成员可见，一级仅空间管理员、超级管理员可创建；二级还允许当前空间 PMO 创建。</ViewFieldHelp></div><Select size="sm" h={40} classNames={folderSelectStyles} rightSection={folderSelectArrow} noDefaultIcon withinPortal zIndex={1500} dropdownOpened={dropdown === 'scope'} onDropdownOpen={() => setDropdown('scope')} onDropdownClose={() => setDropdown(undefined)} aria-label="文件夹归属" value={ownership} data={[...(canCreateSpace ? [{ value: 'space', label: '空间' }] : []), { value: 'personal', label: '个人' }]} allowDeselect={false} disabled={submitting} onChange={changeOwnership} /></div> : null}
                {child ? <div className="flex flex-col gap-2"><div className="flex items-center gap-1"><label>上级文件夹</label><ViewFieldHelp label="上级文件夹">{`目录可见范围和管理权限继承一级文件夹「${inheritedRoot?.name ?? ''}」，不能单独授权。${folder ? '移动后，本文件夹继承目标一级目录权限，其中的视图保留各自权限。' : ''}`}</ViewFieldHelp></div><Select size="sm" h={40} classNames={folderSelectStyles} rightSection={folderSelectArrow} noDefaultIcon withinPortal zIndex={1500} dropdownOpened={dropdown === 'parent'} onDropdownOpen={() => setDropdown('parent')} onDropdownClose={() => setDropdown(undefined)} aria-label="上级文件夹" data={roots.map(item => ({ value: item.id, label: item.name }))} value={parentId} allowDeselect={false} disabled={submitting} onChange={(value: string | null) => setParentId(value ?? '')} /></div> : null}
                {spaceRoot ? <div className="flex flex-col gap-2"><div className="flex items-center gap-1"><label htmlFor={`${formId}-business`}>业务线 *</label><ViewFieldHelp label="业务线">支持选择一级或二级业务线，文件夹使用业务线名称；已创建文件夹的业务线不可重复选择。</ViewFieldHelp></div>
                    <CascaderSelect opened={dropdown === 'business'} onOpenChange={open => setDropdown(open ? 'business' : undefined)} className="w-full" options={businessOptions} value={selectedBusiness ? selectedBusiness.parentId ? [selectedBusiness.parentId, selectedBusiness.id] : businessChildren.has(selectedBusiness.id) ? [selectedBusiness.id, selectedBusiness.id] : [selectedBusiness.id] : []}
                        searchable searchPlaceholder="搜索业务线" searchInputHeight={28} columnWidth={208} maxWidth={440} maxHeight={240}
                        matchTriggerWidth={false} position="bottom-start" withinPortal zIndex={1500} disabled={submitting} placeholder="请选择业务线"
                        emptyText={<EmptyState variant="compact" label="暂无可用业务线" />} selectProps={{ id: `${formId}-business`, 'aria-label': '业务线', size: 'sm', h: 40, classNames: { input: styles.fieldInput }, allowDeselect: false }}
                        renderValue={() => selectedBusiness ? selectedBusiness.parentId ? `${catalog.businesses.find(business => business.id === selectedBusiness.parentId)?.name ?? ''} / ${selectedBusiness.name}` : selectedBusiness.name : null}
                        onChange={path => setBusinessId(path[path.length - 1] ?? '')} />
                </div> : <div className="flex flex-col gap-2"><div className="flex items-center gap-1"><label htmlFor={`${formId}-name`}>文件夹名称 *</label><ViewFieldHelp label="文件夹名称">最多 20 字，同级下不可重名。</ViewFieldHelp></div><Input size="sm" h={40} classNames={{ input: styles.formNameInput }} id={`${formId}-name`} aria-label="文件夹名称" autoFocus data-autofocus required maxLength={20} placeholder="如：迭代跟踪、晨会" value={name} disabled={submitting} onChange={event => setName(event.currentTarget.value)} /></div>}
            </div>
        </form>
        <Modal.Footer className={styles.formFooter}><Button type="secondary" size="md" h={40} disabled={submitting} onClick={onClose}>取消</Button><Button form={formId} htmlType="submit" type="primary" size="md" h={40} loading={submitting} disabled={submitting || !valid}>{folder ? '保存' : '确定'}</Button></Modal.Footer>
    </Modal>;
}
