import { beforeEach, describe, expect, it } from 'vitest';
import { readFeedbackWriteAttempt, rememberFeedbackWriteAttempt } from './feedbackWriteAttempt';

describe('feedback pending writes across panel remounts', () => {
    beforeEach(() => sessionStorage.clear());
    it('retains the exact version/body/key and isolates users and tickets', () => {
        const attempt = { key: 'stable', request: { kind: 'action' as const, input: { action: 'accept' as const, expectedVersion: 3 } } };
        rememberFeedbackWriteAttempt('user-a', 'feedback-a', attempt);
        expect(readFeedbackWriteAttempt('user-a', 'feedback-a')).toEqual(attempt);
        expect(readFeedbackWriteAttempt('user-b', 'feedback-a')).toBeNull();
        expect(readFeedbackWriteAttempt('user-a', 'feedback-b')).toBeNull();
        rememberFeedbackWriteAttempt('user-a', 'feedback-a', null);
        expect(readFeedbackWriteAttempt('user-a', 'feedback-a')).toBeNull();
    });
});
