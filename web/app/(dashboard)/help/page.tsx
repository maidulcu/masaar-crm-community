import { helpArticles } from '@/lib/help'
import { HelpIndex } from '@/components/help/HelpViews'

export default function HelpPage() {
  return <HelpIndex articles={helpArticles()} />
}
