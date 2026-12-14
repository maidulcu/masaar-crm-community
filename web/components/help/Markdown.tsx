import Link from 'next/link'
import { safeUrl } from '@/lib/safeUrl'
import type { Block, Inline, ListItem } from '@/lib/helpMarkdown'

function Inlines({ v }: { v: Inline[] }) {
  return (
    <>
      {v.map((i, k) => {
        switch (i.t) {
          case 'text': return <span key={k}>{i.v}</span>
          case 'strong': return <strong key={k} className="font-semibold text-surface-900"><Inlines v={i.v} /></strong>
          case 'em': return <em key={k}><Inlines v={i.v} /></em>
          case 'code': return <code key={k} className="px-1 py-0.5 rounded bg-surface-100 text-[0.85em] font-mono">{i.v}</code>
          case 'link': {
            const href = i.href.startsWith('#') ? i.href : safeUrl(i.href)
            if (!href) return <Inlines key={k} v={i.v} />
            const cls = 'text-primary-600 hover:underline'
            return href.startsWith('/') || href.startsWith('#')
              ? <Link key={k} href={href} className={cls}><Inlines v={i.v} /></Link>
              : <a key={k} href={href} target="_blank" rel="noopener noreferrer" className={cls}><Inlines v={i.v} /></a>
          }
        }
      })}
    </>
  )
}

export function Markdown({ blocks }: { blocks: Block[] }) {
  return (
    <div className="space-y-3 text-sm leading-6 text-surface-700">
      {blocks.map((b, k) => {
        switch (b.t) {
          case 'h':
            return b.level === 2
              ? <h2 key={k} id={b.id} className="text-base font-semibold text-surface-900 pt-3 scroll-mt-20"><Inlines v={b.v} /></h2>
              : <h3 key={k} id={b.id} className="text-sm font-semibold text-surface-900 pt-2 scroll-mt-20"><Inlines v={b.v} /></h3>
          case 'p': return <p key={k}><Inlines v={b.v} /></p>
          case 'ul': return <ul key={k} className="list-disc ps-5 space-y-1">{b.items.map((it, j) => <Item key={j} it={it} />)}</ul>
          case 'ol': return <ol key={k} className="list-decimal ps-5 space-y-1">{b.items.map((it, j) => <Item key={j} it={it} />)}</ol>
          case 'note': return <div key={k} className="border-s-4 border-primary-300 bg-primary-50/60 rounded-e-lg px-4 py-2"><Markdown blocks={b.v} /></div>
          case 'code': return <pre key={k} dir="ltr" className="bg-surface-900 text-surface-50 text-xs rounded-lg p-3 overflow-x-auto"><code>{b.v}</code></pre>
          case 'table':
            return (
              <div key={k} className="overflow-x-auto">
                <table className="min-w-full text-sm border border-surface-200 rounded-lg">
                  <thead className="bg-surface-50"><tr>{b.head.map((c, j) => <th key={j} className="text-start font-semibold px-3 py-2 border-b border-surface-200"><Inlines v={c} /></th>)}</tr></thead>
                  <tbody>{b.rows.map((r, j) => <tr key={j} className="border-b border-surface-100 last:border-0">{r.map((c, n) => <td key={n} className="px-3 py-2 align-top"><Inlines v={c} /></td>)}</tr>)}</tbody>
                </table>
              </div>
            )
        }
      })}
    </div>
  )
}

function Item({ it }: { it: ListItem }) {
  return (
    <li>
      <Inlines v={it.v} />
      {it.sub && (
        <ul className="list-[circle] ps-5 mt-1 space-y-1">
          {it.sub.map((v, j) => <li key={j}><Inlines v={v} /></li>)}
        </ul>
      )}
    </li>
  )
}
