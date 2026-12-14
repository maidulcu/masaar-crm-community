'use client'
import Link from 'next/link'
import { useMemo, useState } from 'react'
import { Header } from '@/components/layout/Header'
import { useLang } from '@/context/LangContext'
import { Markdown } from './Markdown'
import type { Block } from '@/lib/helpMarkdown'

export interface HelpVersionData { title: string; summary: string; section: string; blocks: Block[]; text: string }
export interface HelpArticleData { slug: string; en: HelpVersionData; ar?: HelpVersionData }

const GITHUB = 'https://github.com/maidulcu/masaar-crm-community/blob/main/web/content/help/'

function pick(a: HelpArticleData, lang: string) {
  return lang === 'ar' && a.ar ? a.ar : a.en
}

export function HelpIndex({ articles }: { articles: HelpArticleData[] }) {
  const { lang, t } = useLang()
  const [q, setQ] = useState('')
  const shown = useMemo(() => {
    const words = q.toLowerCase().split(/\s+/).filter(Boolean)
    if (!words.length) return articles
    return articles.filter((a) => {
      const hay = [a.en, a.ar].filter(Boolean).map((v) => `${v!.title} ${v!.summary} ${v!.text}`).join(' ').toLowerCase()
      return words.every((w) => hay.includes(w))
    })
  }, [q, articles])

  const sections: [string, HelpArticleData[]][] = []
  for (const a of shown) {
    const s = pick(a, lang).section || t('عام', 'General')
    const found = sections.find(([name]) => name === s)
    if (found) found[1].push(a)
    else sections.push([s, [a]])
  }

  return (
    <div className="flex flex-col flex-1 min-h-0">
      <Header title={t('المساعدة', 'Help')} />
      <main className="flex-1 overflow-y-auto p-6 bg-surface-50">
        <div className="max-w-4xl space-y-6">
          <input
            type="search"
            autoFocus
            value={q}
            onChange={(e) => setQ(e.target.value)}
            placeholder={t('ابحث في المساعدة… مثلاً: واتساب، فاتورة، إيجار', 'Search help… e.g. WhatsApp, invoice, lease')}
            aria-label={t('بحث', 'Search')}
            className="w-full px-4 py-2.5 border border-surface-200 rounded-xl text-sm bg-white focus:outline-none focus:ring-2 focus:ring-primary-500"
          />
          {shown.length === 0 && <p className="text-sm text-surface-500">{t('لا توجد نتائج.', 'Nothing found.')}</p>}
          {sections.map(([name, list]) => (
            <section key={name} className="space-y-2">
              <h2 className="text-xs font-semibold uppercase tracking-wide text-surface-500">{name}</h2>
              <div className="grid sm:grid-cols-2 gap-3">
                {list.map((a) => {
                  const v = pick(a, lang)
                  return (
                    <Link key={a.slug} href={`/help/${a.slug}`} className="block bg-white rounded-xl border border-surface-200 p-4 hover:border-primary-300 hover:shadow-card transition">
                      <p className="text-sm font-semibold text-surface-900">{v.title}</p>
                      {v.summary && <p className="text-xs text-surface-600 mt-1">{v.summary}</p>}
                    </Link>
                  )
                })}
              </div>
            </section>
          ))}
        </div>
      </main>
    </div>
  )
}

export function HelpArticleView({ article, related }: { article: HelpArticleData; related: HelpArticleData[] }) {
  const { lang, t } = useLang()
  const v = pick(article, lang)
  const file = lang === 'ar' && article.ar ? `${article.slug}.ar.md` : `${article.slug}.md`
  return (
    <div className="flex flex-col flex-1 min-h-0">
      <Header title={v.title} back="/help" />
      <main className="flex-1 overflow-y-auto p-6 bg-surface-50">
        <div className="max-w-5xl flex flex-col lg:flex-row gap-6">
          <article className="flex-1 min-w-0 bg-white rounded-xl border border-surface-200 p-6">
            {lang === 'ar' && !article.ar && (
              <p className="text-xs text-surface-500 mb-3">هذه المقالة غير متوفرة بالعربية بعد.</p>
            )}
            <div dir={lang === 'ar' && article.ar ? 'rtl' : 'ltr'}>
              {v.summary && <p className="text-sm text-surface-600 mb-4">{v.summary}</p>}
              <Markdown blocks={v.blocks} />
            </div>
            <p className="text-[11px] text-surface-400 pt-6">
              {t('هل وجدت خطأ؟ ', 'Something wrong or missing? ')}
              <a href={GITHUB + file} target="_blank" rel="noopener noreferrer" className="underline">{t('عدّل هذه الصفحة على GitHub', 'Edit this page on GitHub')}</a>
            </p>
          </article>
          {related.length > 0 && (
            <aside className="lg:w-48 shrink-0 space-y-1">
              <p className="text-xs font-semibold text-surface-500 mb-1">{t('مقالات أخرى', 'More articles')}</p>
              {related.map((a) => (
                <Link key={a.slug} href={`/help/${a.slug}`} className="block text-xs text-primary-600 hover:underline">{pick(a, lang).title}</Link>
              ))}
            </aside>
          )}
        </div>
      </main>
    </div>
  )
}
