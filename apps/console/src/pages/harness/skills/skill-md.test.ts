import { describe, expect, it } from "vitest"
import { parseSkillMd } from "./skill-md"

describe("parseSkillMd", () => {
  it("splits YAML frontmatter from the body and unwraps quoted fields", () => {
    const doc = parseSkillMd(
      [
        "---",
        "name: docx",
        'description: "Use this for Word."',
        "resident: true",
        "---",
        "",
        "# DOCX creation",
        "",
        "A .docx file is a ZIP.",
        "",
      ].join("\n"),
    )
    expect(doc.hasFrontmatter).toBe(true)
    expect(doc.name).toBe("docx")
    expect(doc.description).toBe("Use this for Word.")
    expect(doc.extraFields).toEqual([{ key: "resident", value: "true" }])
    expect(doc.body).toBe("# DOCX creation\n\nA .docx file is a ZIP.\n")
  })

  it("treats files without a closed frontmatter fence as plain markdown", () => {
    const doc = parseSkillMd("# Title\n\nhello\n")
    expect(doc).toEqual({
      hasFrontmatter: false,
      name: null,
      description: null,
      extraFields: [],
      body: "# Title\n\nhello\n",
    })
  })
})
