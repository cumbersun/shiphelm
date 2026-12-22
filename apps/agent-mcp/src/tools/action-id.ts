import { Injectable } from '@nestjs/common';
import { randomUUID } from 'node:crypto';

export const ACTION_ID_PATTERN = /^act_\d{13}_[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;

@Injectable()
export class ActionIdFactory {
    create(now = Date.now()): string {
        return `act_${now}_${randomUUID()}`;
    }
}
