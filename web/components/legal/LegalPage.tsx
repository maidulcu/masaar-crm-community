import Link from 'next/link'
import type { ReactNode } from 'react'

// The hosted service's operator and legal contact come from the deployment's settings, so the
// public code names no company. Self-hosted installs can point NEXT_PUBLIC_TERMS_URL and
// NEXT_PUBLIC_PRIVACY_URL at their own documents instead.
export const OPERATOR = process.env.NEXT_PUBLIC_OPERATOR_NAME || 'the operator of this service'
export const LEGAL_EMAIL = process.env.NEXT_PUBLIC_LEGAL_EMAIL || ''
// Where the service's servers and database are, e.g. "the European Union". Shown on /privacy.
export const DATA_LOCATION = process.env.NEXT_PUBLIC_DATA_LOCATION || ''

export const LEGAL_UPDATED = '17 December 2026'

export function Contact() {
  return LEGAL_EMAIL
    ? <a href={`mailto:${LEGAL_EMAIL}`} className="text-primary-600 hover:underline">{LEGAL_EMAIL}</a>
    : <>the contact details shown in the app</>
}

export function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="space-y-3">
      <h2 className="text-lg font-semibold text-surface-900">{title}</h2>
      <div className="space-y-3 text-sm leading-relaxed text-surface-700">{children}</div>
    </section>
  )
}

export function LegalPage({ title, arabicNote, children }: { title: string; arabicNote: string; children: ReactNode }) {
  return (
    <div className="min-h-screen bg-surface-50" dir="ltr">
      <header className="border-b border-surface-200 bg-white">
        <div className="mx-auto flex max-w-3xl items-center justify-between px-5 py-4">
          <Link href="/" className="font-bold text-surface-900">Masaar</Link>
          <nav className="flex gap-4 text-sm text-surface-600">
            <Link href="/terms" className="hover:text-surface-900">Terms</Link>
            <Link href="/privacy" className="hover:text-surface-900">Privacy</Link>
            <Link href="/login" className="hover:text-surface-900">Sign in</Link>
          </nav>
        </div>
      </header>
      <main className="mx-auto max-w-3xl px-5 py-10">
        <article className="space-y-8 rounded-2xl border border-surface-200 bg-white p-6 sm:p-10">
          <div className="space-y-2">
            <h1 className="text-2xl font-bold text-surface-900">{title}</h1>
            <p className="text-xs text-surface-500">Last updated {LEGAL_UPDATED}</p>
            <p className="text-sm text-surface-600" dir="rtl">{arabicNote}</p>
          </div>
          {children}
        </article>
      </main>
    </div>
  )
}
