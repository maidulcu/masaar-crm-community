import { notFound } from 'next/navigation'
import { helpArticle, helpArticles } from '@/lib/help'
import { HelpArticleView } from '@/components/help/HelpViews'

export const dynamicParams = false

export function generateStaticParams() {
  return helpArticles().map((a) => ({ slug: a.slug }))
}

export default async function HelpArticlePage({ params }: { params: Promise<{ slug: string }> }) {
  const { slug } = await params
  const article = helpArticle(slug)
  if (!article) notFound()
  const related = helpArticles().filter((a) => a.slug !== slug && a.en.section === article.en.section)
  return <HelpArticleView article={article} related={related} />
}
