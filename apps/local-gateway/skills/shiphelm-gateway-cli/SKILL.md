---
name: shiphelm-gateway-cli
description: shiphelm-gateway CLI 命令参考。平台任务流程、用户确认与上报规范见任务 prompt。触发词：shiphelm-gateway-cli、shiphelm-gateway、本地代理、执行平台任务。
---

# ShipHelm Gateway CLI

与 ShipHelm 平台的 HTTP 交互一律使用 `shiphelm-gateway` CLI，**不要**使用 MCP `platform.*` 工具。

执行流程、用户确认、产物规范、禁止项由 **任务 prompt** 约定；本 Skill 仅提供 CLI 用法。

## 何时调用 task get

`shiphelm-gateway` 通常已在 prompt 注入 `business_context`、`skill_key`、`expected_output`、`metadata`。仅在以下情况再执行 `task get`：

- prompt 中任务详情缺失或已过期
- 需要确认 ShipHelm 业务对象关系图、`space_id` 或 fallback external ids

## 命令

读取或刷新任务详情：

```bash
shiphelm-gateway task get --task-id <task_id> --json
```

上报运行中：

```bash
shiphelm-gateway task status update \
  --task-id <task_id> \
  --status running \
  --note "<note>" \
  --json
```

上传产物（返回 `artifact_id`）：

```bash
shiphelm-gateway artifact upload \
  --task-id <task_id> \
  --file <artifact_file_path> \
  --title "<artifact_title>" \
  --json
```

**产物含本地文件引用时的高级用法**（md / html 里有 `![](./images/foo.png)` 这类引用）：

后端在启用对象存储图床后，会把被引用的本地文件上传至独立存储前缀（`image-bed/`），并将持久化 URL 回填到主产物。CLI 用法：

```bash
# 1. 把被引用的本地文件按 "相对路径 -> base64" 写到一个 JSON 文件
python3 -c '
import base64, json, pathlib, sys
out = {}
for p in sys.argv[1:]:
    out[p] = base64.b64encode(pathlib.Path(p).read_bytes()).decode()
print(json.dumps(out, ensure_ascii=False))
' ./images/foo.png ./docs/spec.md > /tmp/refs.json

# 2. 上传时携带 --workdir + --input-materials
shiphelm-gateway artifact upload \
  --task-id <task_id> \
  --file <artifact_file_path> \
  --title "<artifact_title>" \
  --workdir "<agent 工作区绝对路径>" \
  --input-materials /tmp/refs.json \
  --json
```

CLI 响应里 `referenced_artifacts` 数组列出每个引用文件结果：

```json
{
  "artifact_id": "<主 artifact_id>",
  "referenced_artifacts": [
    {
      "original_path": "./images/foo.png",
      "found": true,
      "public_url": "https://storage.example.com/image-bed/.../foo.png",
      "artifact_id": "<副 artifact_id>",
      "size_bytes": 12345,
      "checksum_sha256": "..."
    },
    {
      "original_path": "/etc/passwd",
      "found": false,
      "skipped": true,
      "skip_reason": "outside_input_materials"
    }
  ],
  "ref_replace_note": "replaced 1 local refs; 1 skipped"
}
```

`skip_reason` 常见值：

| reason | 含义 |
|--------|------|
| `outside_input_materials` | agent 没在 `--input-materials` JSON 里带这个文件 |
| `mime_not_allowed` | 图床白名单未涵盖（默认仅 `image/*` / `text/*` / `application/pdf` / `application/json`） |
| `too_large` | 单文件 > 5MB（`ImageBed.MaxBytes`） |
| `exceeds_max_refs` | 单产物引用数 > 100 |
| `image_bed_disabled` | 后端图床未启用（运维开关） |
| `image_bed_put_failed` | 其他上传失败（网络 / 凭据），查后端日志 |

不传 `--workdir` 也不传 `--input-materials` 时，CLI 走基础逻辑，不做引用替换；产物中的本地路径保持原样。

读取产物内容：

```bash
shiphelm-gateway artifact get \
  --artifact-id <artifact_id> \
  --output <output_file_path>
```

提交任务结果（产物已上传）：

```bash
shiphelm-gateway task result submit \
  --task-id <task_id> \
  --summary "<summary>" \
  --result-text "<result_text>" \
  --artifact-id <artifact_id> \
  --metadata-json '{"contextSnapshotId":"<snapshot_id>","citedExternalIds":["<external_id>"]}' \
  --json
```

上传失败时回传完整正文（正文过长可用 `--result-text-file <path>`）：

```bash
shiphelm-gateway task result submit \
  --task-id <task_id> \
  --summary "<summary>" \
  --result-text "<完整产物正文>" \
  --metadata-json '{"contextSnapshotId":"<snapshot_id>","citedExternalIds":["<external_id>"],"artifactUploadFailed":true}' \
  --json
```

失败兜底提交：

```bash
shiphelm-gateway task result submit \
  --task-id <task_id> \
  --summary "任务执行失败：<error_summary>" \
  --result-text "<已执行步骤、失败点、错误信息、建议后续操作>" \
  --metadata-json '{"contextSnapshotId":"<snapshot_id>","citedExternalIds":["<external_id>"],"errorReason":"<error_reason>"}' \
  --json
```

## CLI 备注

| 项 | 说明 |
|----|------|
| 多个 artifact | `task result submit` 可重复传入 `--artifact-id` |
| 上下文来源 | 优先以任务 prompt 注入的上下文与显式配置的平台上下文源为准 |
| `--result-text` | 产物已上传时通常写简短摘要；上传失败时写入完整正文 |
