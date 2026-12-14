// Loads the help articles (content/help/<slug>.md, Arabic in <slug>.ar.md) at build time. Only
// server components may import this file: it reads the file system.
import fs from 'node:fs'
import path from 'node:path'
import { blocksText, parseBlocks, splitFrontMatter, type Block, type HelpMeta } from './helpMarkdown'

export interface HelpVersion extends HelpMeta {
  blocks: Block[]
  text: string // plain text, for search
}

export interface HelpArticle {
  slug: string
  en: HelpVersion
  ar?: HelpVersion
}

const dir = path.join(process.cwd(), 'content', 'help')

function load(file: string): HelpVersion {
  const { meta, body } = splitFrontMatter(fs.readFileSync(file, 'utf8'))
  const blocks = parseBlocks(body)
  return {
    title: meta.title || path.basename(file, '.md'),
    summary: meta.summary || '',
    order: Number(meta.order) || 999,
    section: meta.section || '',
    blocks,
    text: blocksText(blocks),
  }
}

export function helpArticles(): HelpArticle[] {
  const files = fs.readdirSync(dir).filter((f) => f.endsWith('.md') && !f.endsWith('.ar.md') && f !== 'README.md')
  return files
    .map((f) => {
      const slug = f.slice(0, -3)
      const ar = path.join(dir, `${slug}.ar.md`)
      return { slug, en: load(path.join(dir, f)), ar: fs.existsSync(ar) ? load(ar) : undefined }
    })
    .sort((a, b) => a.en.order - b.en.order || a.slug.localeCompare(b.slug))
}

export function helpArticle(slug: string): HelpArticle | undefined {
  return helpArticles().find((a) => a.slug === slug)
}
