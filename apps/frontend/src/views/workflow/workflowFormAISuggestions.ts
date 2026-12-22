import type { WorkflowFormField, WorkflowOutputSchema } from './workflowTypes';

export function workflowFieldAISuggestionsEnabled(schema: WorkflowOutputSchema | undefined, field: WorkflowFormField): boolean {
    return field.aiReview !== false && (field.aiSuggestions ?? (schema?.aiSuggestions === true));
}
