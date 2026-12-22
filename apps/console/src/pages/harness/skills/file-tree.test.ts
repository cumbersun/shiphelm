import { describe, expect, it } from "vitest"
import {
  buildFileTree,
  validateNewSkillFilePath,
} from "./file-tree"

describe("buildFileTree", () => {
  it("nests directories and sorts folders before files", () => {
    const tree = buildFileTree([
      { path: "SKILL.md", size: 12, is_text: true },
      { path: "references/FOO.md", size: 8, is_text: true },
      { path: "assets/api.json", size: 2, is_text: true },
    ])
    expect(tree.map((n) => n.name)).toEqual(["assets", "references", "SKILL.md"])
    expect(tree[0]).toMatchObject({
      kind: "dir",
      path: "assets",
      children: [{ kind: "file", name: "api.json", path: "assets/api.json" }],
    })
    expect(tree[2]).toMatchObject({ kind: "file", name: "SKILL.md", path: "SKILL.md" })
  })
})

describe("validateNewSkillFilePath", () => {
  const existing = ["SKILL.md", "assets/api.json"]

  it("accepts a new text path", () => {
    expect(validateNewSkillFilePath("references/notes.md", existing)).toBeNull()
  })

  it("rejects empty, traversal, duplicate, and binary", () => {
    expect(validateNewSkillFilePath("  ", existing)).toBe("请填写文件路径")
    expect(validateNewSkillFilePath("../x.md", existing)).toBe("路径不合法")
    expect(validateNewSkillFilePath("SKILL.md", existing)).toBe("文件已存在")
    expect(validateNewSkillFilePath("icon.png", existing)).toBe("只支持在线文本文件")
  })
})
