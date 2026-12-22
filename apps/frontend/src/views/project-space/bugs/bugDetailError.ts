import { isAxiosError } from 'axios';
import { getApiErrorCode } from '@/utils/request';

export function isBugDetailNotFound(error: unknown): boolean {
    // request normalizes backend errors into Error and retains a string apiCode.
    // Older BUG endpoints return only this exact message (bug_logic.go).
    return (isAxiosError(error) && error.response?.status === 404)
        || getApiErrorCode(error) === 'BUG_NOT_FOUND'
        || (error instanceof Error && error.message.trim().toLowerCase() === 'bug not found');
}
