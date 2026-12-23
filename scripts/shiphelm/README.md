# ShipHelm 候选源码导出

`export-candidate.py` 使用 Git 和 Python 3，把固定提交中已审核的普通文件导出到本地新建目录。清单采用 UTF-8，首行为 `commit <完整提交 ID>`，此后逐行填写仓库根目录相对文件名。文件内容和可执行位取自提交。导出目录可用于后续内容检查及可重建性比对。

```bash
python3 scripts/shiphelm/export-candidate.py \
  --repo . \
  --commit "$SHIPHELM_APPROVED_COMMIT" \
  --manifest /path/to/approved-paths.txt \
  --destination /path/to/new-staging-directory
```

路径按实际文件精确匹配。目录、Git 元数据路径、子模块、符号链接、重复条目及越界路径会报错。目标须为不存在的本地目录。此命令的出口为工作文件，正式公开仓库提交由发布负责人另行创建并按发布审批流程批准。

正式导出前，由仓库维护负责人确认候选提交和逐文件批准清单，由授权负责人确认许可证、第三方声明及资产授权，由内容负责人核对源码及制品的内部内容和凭据扫描结论，由发布负责人核对构建与分发制品的版本、摘要和审批记录。正式推送和发布前须获取明确授权（见根 [AGENTS.md](../../AGENTS.md) 与 [路线图](../../docs/roadmap.md)）。
