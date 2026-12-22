import { boundArtifactTarget, artifactTargetCollection } from './artifact-target';
import { Injectable } from '@nestjs/common';
import { z, ZodError } from 'zod';
import type { McpTool, McpToolResult } from './mcp-tool.interface';
import { requiredStableId, withConfirmToken } from './input-schema';
import { fromValidationError, toToolResult } from './result';
import { buildConfirmSummary } from './confirmation/confirm-summary';
import { AgentWriteExecutor } from './write-tool-executor.service';

const artifactUploadCompleteInput = {
    target: boundArtifactTarget.optional().describe("prepare返回的规范target，MIS/Bug/项目必传；不能在此更换归属。"),
    upload_id: requiredStableId.describe(
        'The upload_id returned by codrive.artifact.upload.prepare. '
        + 'Call this only after the PUT to the prepared URL has finished successfully.',
    ),
};

const artifactUploadCompleteSchema = z.object(artifactUploadCompleteInput).strict();

@Injectable()
export class ArtifactUploadCompleteTool implements McpTool {
    readonly name = 'codrive.artifact.upload.complete';
    readonly description = 'Register the file after the prepared HTTP PUT returns 2xx. Pass the upload_id and '
        + 'canonical target returned by prepare. The destination and file metadata come from prepare. '
        + 'A local JPG or PNG screenshot on a Bug returns attachment_id under the Bug description beside “上传附件”. '
        + 'A Bug document returns document_id in Bug Documents. '
        + 'Project materials have a material_id; work item and mission artifacts have an artifact_id. '
        + 'If the upload is missing or its bytes do not match the prepared declaration, this tool returns '
        + 'UPLOAD_NOT_FOUND or UPLOAD_INTEGRITY_FAILED. Correct the PUT before retrying complete. '
        + 'Retrying a successful upload_id returns the same record. '
        + 'This is a user-visible write: call it directly, and if the server returns a confirmation ticket, resend '
        + 'the same call with confirm_token once the user approves.';
    readonly inputSchema = withConfirmToken(artifactUploadCompleteInput);

    constructor(private readonly executor: AgentWriteExecutor) {}

    async handle(args: Record<string, unknown>): Promise<McpToolResult> {
        try {
            const input = artifactUploadCompleteSchema.parse(args);
            return this.executor.execute({
                tool: this.name,
                target: { type: 'artifact_upload', id: input.upload_id },
                arguments: input,
                confirmSummary: buildConfirmSummary('登记已上传文件', {
                    upload: input.upload_id,
                    ...(input.target ? { owner: input.target.id } : {}),
                }, [['owner', input.target ? { bug: 'Bug', project: '项目', mission: '独立任务', work_item: '工作项' }[input.target.type] : '所属对象'], ['upload', '上传记录']]),
                method: 'POST',
                path: input.target && input.target.type !== 'work_item'
                    ? `/api/agent/${artifactTargetCollection(input.target.type)}/${encodeURIComponent(input.target.id)}/artifact-uploads/${encodeURIComponent(input.upload_id)}:complete`
                    : `/api/agent/artifact-uploads/${encodeURIComponent(input.upload_id)}:complete`,
            });
        } catch (error) {
            if (error instanceof ZodError) return toToolResult(fromValidationError(error, artifactUploadCompleteSchema));
            throw error;
        }
    }
}
