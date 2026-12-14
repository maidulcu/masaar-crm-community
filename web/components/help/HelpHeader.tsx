'use client'
import Link from 'next/link'
import { useAuthStore } from '@/store/auth'
import { useLang } from '@/context/LangContext'
import { Header } from '@/components/layout/Header'

// Signed-in users get the app header (notifications, account). Visitors get a plain header:
// the app header calls signed-in APIs.
export function HelpHeader({ title, back }: { title: string; back?: string }) {
  const { token, ready } = useAuthStore()
  const { lang, setLang, t } = useLang()
  if (ready && token) return <Header title={title} back={back} />

  return (
    <header className="h-16 flex items-center justify-between px-6 bg-white/80 backdrop-blur-md border-b border-surface-200/70 shrink-0 sticky top-0 z-30">
      <div className="flex items-center gap-3 min-w-0">
        <Link href="/" className="flex items-center gap-2 shrink-0" aria-label="Masaar">
          <span className="w-8 h-8 rounded-lg bg-primary-600 text-white font-bold flex items-center justify-center">M</span>
          <span className="font-semibold text-surface-900 hidden sm:inline">Masaar</span>
        </Link>
        <span className="text-surface-300" aria-hidden="true">/</span>
        {back && (
          <Link href={back} aria-label={t('رجوع', 'Back')} className="text-surface-500 hover:text-surface-900 rtl:rotate-180 rounded-md p-0.5">
            <span aria-hidden="true">←</span>
          </Link>
        )}
        <h1 className="font-semibold text-surface-900 text-[15px] tracking-tight truncate">{title}</h1>
      </div>
      <div className="flex items-center gap-2">
        <button
          type="button"
          onClick={() => setLang(lang === 'ar' ? 'en' : 'ar')}
          className="text-xs font-medium px-2.5 py-1.5 rounded-lg border border-surface-200 text-surface-600 hover:bg-surface-50"
        >
          {lang === 'ar' ? 'EN' : 'عربي'}
        </button>
        <Link href="/login" className="text-sm font-medium px-3 py-1.5 rounded-lg bg-primary-600 text-white hover:bg-primary-700">
          {t('تسجيل الدخول', 'Sign in')}
        </Link>
      </div>
    </header>
  )
}
