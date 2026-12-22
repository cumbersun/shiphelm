export type SkillMdField = { key: string; value: string }

export type SkillMdDoc = {
  hasFrontmatter: boolean
  name: string | null
  description: string | null
  extraFields: SkillMdField[]
  body: string
}

const FENCE = /^---\r?\n([\s\S]*?)\r?\n---\r?\n?([\s\S]*)$/

function unquote(raw: string): string {
  const value = raw.trim()
  if (
    (value.startsWith('"') && value.endsWith('"') && value.length >= 2) ||
    (value.startsWith("'") && value.endsWith("'") && value.length >= 2)
  ) {
    return value.slice(1, -1).replace(/\\(["'])/g, "$1")
  }
  return value
}

function parseFields(block: string): Record<string, string> {
  const fields: Record<string, string> = {}
  for (const line of block.split(/\r?\n/)) {
    const match = /^([A-Za-z0-9_-]+):\s*(.*)$/.exec(line)
    if (!match) continue
    const key = match[1]!
    fields[key] = unquote(match[2] ?? "")
  }
  return fields
}

export function parseSkillMd(content: string): SkillMdDoc {
  const match = FENCE.exec(content)
  if (!match) {
    return {
      hasFrontmatter: false,
      name: null,
      description: null,
      extraFields: [],
      body: content,
    }
  }
  const fields = parseFields(match[1] ?? "")
  const name = fields.name?.trim() || null
  const description = fields.description?.trim() || null
  const extraFields = Object.entries(fields)
    .filter(([key]) => key !== "name" && key !== "description")
    .map(([key, value]) => ({ key, value }))
  return {
    hasFrontmatter: true,
    name,
    description,
    extraFields,
    body: (match[2] ?? "").replace(/^\r?\n/, ""),
  }
}
