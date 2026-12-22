import type { UserGroupType } from '@/api/userGroupApi';

export const GROUP_TYPE_LABELS: Record<UserGroupType, string> = {
  NORMAL: '普通用户组',
  SPACE_ADMIN: '空间管理员组',
  SYSTEM_ADMIN: '系统管理员组',
  OWNER: 'Owner 组',
};

export const CREATABLE_GROUP_TYPE_OPTIONS: Array<{
  value: UserGroupType;
  label: string;
}> = [
  { value: 'NORMAL', label: GROUP_TYPE_LABELS.NORMAL },
  { value: 'SPACE_ADMIN', label: GROUP_TYPE_LABELS.SPACE_ADMIN },
];

const OWNER_GROUP_OPTION = {
  value: 'OWNER' as const,
  label: GROUP_TYPE_LABELS.OWNER,
};

export function formatGroupType(type: UserGroupType) {
  return GROUP_TYPE_LABELS[type] ?? type;
}

export function groupTypeOptionsForForm(editingType?: UserGroupType) {
  if (editingType === 'OWNER') return [OWNER_GROUP_OPTION];
  return CREATABLE_GROUP_TYPE_OPTIONS;
}

export function isGroupTypeLocked(type?: UserGroupType) {
  return type === 'OWNER';
}
