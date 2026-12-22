import { recordColumns, RecordCells } from '@/components/ui/record-columns';
import { UserAvatar } from '@/components/ui/user-avatar';
import { IconStack2 } from '@/components/ui/icons';
import { OptionLabel } from '@/components/ui/option-label';
import { roleOptions, accessStatusOptions, accountStatusOptions } from '../constant';
import { tableColumns } from '@/lib/table-layout';
import type { Member } from '@/lib/types';
import { IconPencil } from '@/components/ui/icons';
import { Button } from '@/components/ui/button';
import { ScrollArea } from '@/components/ui/scroll-area';
import { businessModules } from '@/modules/registry';
export function MemberTable({
    members,
    edit,
    toggle,
}: {
    members: Member[];
    edit: (member: Member) => void;
    toggle: (member: Member) => void;
}) {
    return (
        <ScrollArea label="成员列表" horizontal className="table-wrap">
            <table className="data-table compact-list member-table" aria-label="成员列表">
                <colgroup>{tableColumns.members.map((width, index) => <col key={index} style={width ? { width } : undefined} />)}</colgroup>
                <thead>
                    <tr>
                        {[
                            '姓名',
                            '账号',
                            '账号状态',
                            '后台身份',
                            '访问状态',
                            '业务模块',
                            ...recordColumns,
                            '操作',
                        ].map((label) => (
                            <th scope="col" key={label} title={label}>{label}</th>
                        ))}
                    </tr>
                </thead>
                <tbody>
                    {members.map((member) => (
                        <tr key={member.user.id}>
                            <td>
                                <div className="flex min-w-0 items-center gap-2">
                                    <UserAvatar small user={member.user} />
                                    <span className="truncate">{member.user.name || member.user.accountLabel}</span>
                                </div>
                            </td>
                            <td title={member.user.accountLabel}>{member.user.accountLabel}</td>
                            <td><OptionLabel options={accountStatusOptions} value={member.accountAvailable ? 'available' : 'unavailable'} /></td>
                            <td className="whitespace-nowrap">
                                <OptionLabel options={roleOptions} value={member.role} />
                            </td>
                            <td className="whitespace-nowrap">
                                <OptionLabel options={accessStatusOptions} value={member.status} />
                            </td>
                            <td>
                                {member.role === 'admin' ? <span className="option-label"><IconStack2 aria-hidden="true" />全部模块</span> : !member.moduleKeys.length ? <span className="muted-text">未分配</span> : businessModules
                                    .filter((module) => member.moduleKeys.includes(module.key))
                                    .map((module) => <span key={module.key} className="option-label mr-2"><module.icon aria-hidden="true" />{module.title}</span>)}
                            </td>
                            <RecordCells record={member} />
                            <td>
                                <div className="flex items-center gap-1">
                                    <Button
                                        size="sm"
                                        variant="subtle"
                                        onClick={() => edit(member)}
                                    >
                                        <IconPencil aria-hidden="true" />
                                        编辑权限
                                    </Button>
                                    <Button
                                        size="sm"
                                        variant={member.status === 'active' ? 'dangerSubtle' : 'subtle'}
                                        onClick={() => toggle(member)}
                                    >
                                        {member.status === 'active'
                                            ? '撤销访问'
                                            : '恢复访问'}
                                    </Button>
                                </div>
                            </td>
                        </tr>
                    ))}
                </tbody>
            </table>
        </ScrollArea>
    );
}
