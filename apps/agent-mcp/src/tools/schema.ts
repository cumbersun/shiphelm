import { z } from 'zod';

// Date/time business formats are validated by /api/agent/*. MCP publishes the
// intended format as documentation without rejecting backend-owned variants.
export const isoDate = z.string()
    .describe('Date value; backend validates the accepted calendar format.');
export const isoDateTime = z.string()
    .describe('Datetime value; backend validates the accepted timestamp format.');
export const utcDateTime = z.string()
    .describe('Timestamp returned by the Agent backend.');
export const isoDateOrEmpty = z.string()
    .describe('Date value or empty string; backend applies update and clearing rules.');
