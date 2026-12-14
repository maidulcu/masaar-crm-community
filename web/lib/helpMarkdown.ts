// A small Markdown parser for the help articles in content/help. It understands the subset the
// articles use (headings, paragraphs, lists, notes, tables, code) and returns plain data, which
// components/help/Markdown.tsx renders as React elements. No HTML is ever passed through.

export type Inline =
  | { t: 'text'; v: string }
  | { t: 'strong'; v: Inline[] }
  | { t: 'em'; v: Inline[] }
  | { t: 'code'; v: string }
  | { t: 'link'; href: string; v: Inline[] }

/** A list item, with at most one level of bullets under it. */
export type ListItem = { v: Inline[]; sub?: Inline[][] }

export type Block =
  | { t: 'h'; level: 2 | 3; id: string; v: Inline[] }
  | { t: 'p'; v: Inline[] }
  | { t: 'ul' | 'ol'; items: ListItem[] }
  | { t: 'note'; v: Block[] }
  | { t: 'code'; v: string }
  | { t: 'table'; head: Inline[][]; rows: Inline[][][] }

export interface HelpMeta {
  title: string
  summary: string
  order: number
  section: string
}

/** Splits "---\nkey: value\n---\nbody" into its front matter and body. */
export function splitFrontMatter(src: string): { meta: Record<string, string>; body: string } {
  const meta: Record<string, string> = {}
  const m = /^---\n([\s\S]*?)\n---\n?/.exec(src)
  if (!m) return { meta, body: src }
  for (const line of m[1].split('\n')) {
    const i = line.indexOf(':')
    if (i > 0) meta[line.slice(0, i).trim()] = line.slice(i + 1).trim()
  }
  return { meta, body: src.slice(m[0].length) }
}

export function slugify(s: string): string {
  return s.toLowerCase().replace(/[^\p{L}\p{N}]+/gu, '-').replace(/^-|-$/g, '')
}

export function parseInline(s: string): Inline[] {
  const out: Inline[] = []
  const re = /`([^`]+)`|\*\*(.+?)\*\*|\[([^\]]+)\]\(([^)\s]+)\)|(?<![\w*])\*([^*\s][^*]*?)\*(?![\w*])/g
  let last = 0
  for (let m = re.exec(s); m; m = re.exec(s)) {
    if (m.index > last) out.push({ t: 'text', v: s.slice(last, m.index) })
    if (m[1] !== undefined) out.push({ t: 'code', v: m[1] })
    else if (m[2] !== undefined) out.push({ t: 'strong', v: parseInline(m[2]) })
    else if (m[3] !== undefined) out.push({ t: 'link', href: m[4], v: parseInline(m[3]) })
    else out.push({ t: 'em', v: parseInline(m[5]) })
    last = m.index + m[0].length
  }
  if (last < s.length) out.push({ t: 'text', v: s.slice(last) })
  return out
}

/** Plain text of inline content, for search and heading ids. */
export function inlineText(v: Inline[]): string {
  return v.map((i) => (i.t === 'text' || i.t === 'code' ? i.v : inlineText(i.v))).join('')
}

const cells = (line: string) => line.trim().replace(/^\||\|$/g, '').split('|').map((c) => parseInline(c.trim()))

export function parseBlocks(src: string): Block[] {
  const lines = src.replace(/\r\n/g, '\n').split('\n')
  const blocks: Block[] = []
  let i = 0
  while (i < lines.length) {
    const line = lines[i]
    if (!line.trim()) { i++; continue }

    if (line.startsWith('```')) {
      const body: string[] = []
      for (i++; i < lines.length && !lines[i].startsWith('```'); i++) body.push(lines[i])
      i++
      blocks.push({ t: 'code', v: body.join('\n') })
      continue
    }
    const h = /^(#{2,3})\s+(.*)$/.exec(line)
    if (h) {
      const v = parseInline(h[2])
      blocks.push({ t: 'h', level: h[1].length as 2 | 3, id: slugify(inlineText(v)), v })
      i++
      continue
    }
    if (line.startsWith('>')) {
      const body: string[] = []
      for (; i < lines.length && lines[i].startsWith('>'); i++) body.push(lines[i].replace(/^>\s?/, ''))
      blocks.push({ t: 'note', v: parseBlocks(body.join('\n')) })
      continue
    }
    if (line.trim().startsWith('|') && i + 1 < lines.length && /^\s*\|[\s:|-]+\|\s*$/.test(lines[i + 1])) {
      const head = cells(line)
      const rows: Inline[][][] = []
      for (i += 2; i < lines.length && lines[i].trim().startsWith('|'); i++) rows.push(cells(lines[i]))
      blocks.push({ t: 'table', head, rows })
      continue
    }
    const list = /^(\s*)([-*]|\d+\.)\s+/.exec(line)
    if (list) {
      const ordered = /\d/.test(list[2])
      const base = list[1].length
      const items: { text: string; sub: string[] }[] = []
      for (; i < lines.length; i++) {
        const l = lines[i]
        const m = /^(\s*)([-*]|\d+\.)\s+(.*)$/.exec(l)
        const last = items[items.length - 1]
        if (m && (m[1].length <= base + 1 || !last)) items.push({ text: m[3], sub: [] })
        else if (m) last.sub.push(m[3])
        else if (l.trim() && /^\s{2,}/.test(l) && last) {
          if (last.sub.length) last.sub[last.sub.length - 1] += ' ' + l.trim()
          else last.text += ' ' + l.trim()
        } else break
      }
      blocks.push({
        t: ordered ? 'ol' : 'ul',
        items: items.map((it) => ({ v: parseInline(it.text), ...(it.sub.length ? { sub: it.sub.map(parseInline) } : {}) })),
      })
      continue
    }
    const para: string[] = []
    for (; i < lines.length && lines[i].trim() && !/^(#{2,3}\s|>|```|\s*([-*]|\d+\.)\s|\s*\|)/.test(lines[i]); i++) para.push(lines[i].trim())
    if (para.length === 0) { para.push(line.trim()); i++ }
    blocks.push({ t: 'p', v: parseInline(para.join(' ')) })
  }
  return blocks
}

/** Plain text of a whole article, for search. */
export function blocksText(blocks: Block[]): string {
  return blocks.map((b) => {
    switch (b.t) {
      case 'h': case 'p': return inlineText(b.v)
      case 'ul': case 'ol': return b.items.map((it) => [inlineText(it.v), ...(it.sub ?? []).map(inlineText)].join(' ')).join(' ')
      case 'note': return blocksText(b.v)
      case 'code': return b.v
      case 'table': return [...b.head, ...b.rows.flat()].map(inlineText).join(' ')
    }
  }).join(' ')
}
