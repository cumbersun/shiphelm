import type { FeedbackUserInfo } from '@/api/feedbackApi';

export const FEEDBACK_USER_INFO_LABELS: Record<keyof FeedbackUserInfo, string> = { uid: '用户 UID', timeZone: '时区', occurredAt: '日期时间', userVersion: '用户版本', market: '市场', walletAddress: '钱包地址', transactionHash: '交易哈希', contractAddress: '合约地址', chain: '链' };
