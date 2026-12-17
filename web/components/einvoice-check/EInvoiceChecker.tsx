'use client'
import Link from 'next/link'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useLang } from '@/context/LangContext'
import { api, type EInvoiceCheckRequest, type EInvoiceCheckResult, type EInvoiceCheckParty } from '@/lib/api'

// Public page: the free UAE e-invoicing checker. The checks run on the server with the same
// PINT AE rules Masaar uses for its own e-invoices (internal/einvoice); nothing is stored.

const SIGNUP_ENABLED = process.env.NEXT_PUBLIC_SIGNUP_ENABLED !== 'false'
const BOOK_A_CALL = 'https://cal.com/masaar/demo'

// Ministerial Decision 243 of 2025 as amended: businesses under AED 50M.
const APPOINT_BY = new Date('2027-03-31T23:59:59+04:00')
const GO_LIVE = new Date('2027-07-01T00:00:00+04:00')
// Start of the countdown bar: when the phased dates for smaller businesses were published.
const ANNOUNCED = new Date('2025-09-01T00:00:00+04:00')

const EMIRATES: [string, string, string][] = [
  ['DXB', 'دبي', 'Dubai'], ['AUH', 'أبوظبي', 'Abu Dhabi'], ['SHJ', 'الشارقة', 'Sharjah'], ['AJM', 'عجمان', 'Ajman'],
  ['RAK', 'رأس الخيمة', 'Ras Al Khaimah'], ['FUJ', 'الفجيرة', 'Fujairah'], ['UAQ', 'أم القيوين', 'Umm Al Quwain'],
]
const LEGAL_TYPES: [string, string, string][] = [
  ['TL', 'رخصة تجارية', 'Trade licence'], ['EID', 'هوية إماراتية', 'Emirates ID'],
  ['PAS', 'جواز سفر', 'Passport'], ['CD', 'قرار مجلس الوزراء', 'Cabinet decision'],
]
const CATEGORIES: [string, string, string][] = [
  ['standard', 'أساسي 5%', 'Standard 5%'], ['zero_rated', 'نسبة صفر', 'Zero rated'],
  ['exempt', 'معفى', 'Exempt'], ['out_of_scope', 'خارج النطاق', 'Out of scope'],
]
const CREDIT_REASONS: [string, string, string][] = [
  ['DL8.61.1.A', 'إلغاء التوريد', 'Supply cancelled'], ['DL8.61.1.B', 'تغيير طبيعة التوريد', 'Nature of the supply changed'],
  ['DL8.61.1.C', 'تعديل المقابل', 'Consideration altered'], ['DL8.61.1.D', 'إعادة السلع أو الخدمات', 'Goods or services returned'],
  ['DL8.61.1.E', 'خطأ في الفاتورة', 'Error in the invoice'], ['VD', 'خصم على الكمية', 'Volume discount'],
]

type BuyerKind = 'business' | 'not_yet' | 'individual'
type Line = { description: string; quantity: string; unit_price: string; vat_category: string }

const emptyParty = (): EInvoiceCheckParty => ({
  name: '', tin: '', trn: '', legal_id: '', legal_id_type: 'TL', legal_authority: '', street: '', city: '', emirate: 'DXB',
})
const emptyLine = (): Line => ({ description: '', quantity: '1', unit_price: '', vat_category: 'standard' })
// Today in the visitor's own time zone (toISOString would give the UTC date, a day off early in the UAE morning).
const today = () => {
  const d = new Date()
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}
const daysUntil = (d: Date, now: number) => Math.max(0, Math.ceil((d.getTime() - now) / 86_400_000))
const aed = (n: number) => n.toLocaleString('en-AE', { minimumFractionDigits: 2, maximumFractionDigits: 2 })

const input = 'w-full rounded-xl border border-surface-200 bg-white px-3 py-2.5 text-sm text-surface-900 placeholder:text-surface-400 transition focus:outline-none focus:border-primary-400 focus:ring-4 focus:ring-primary-100'
const label = 'block text-xs font-medium text-surface-600 mb-1.5'
const card = 'bg-white rounded-2xl border border-surface-200 shadow-card'

// ─── Small pieces ───────────────────────────────────────────────────────────

function Icon({ d, className = 'w-5 h-5' }: { d: string; className?: string }) {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={2} strokeLinecap="round" strokeLinejoin="round" className={className} aria-hidden>
      <path d={d} />
    </svg>
  )
}
const I = {
  check: 'M20 6 9 17l-5-5',
  x: 'M18 6 6 18M6 6l12 12',
  clock: 'M12 7v5l3 2M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0Z',
  file: 'M14 3H6a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9l-6-6ZM14 3v6h6M9 13h6M9 17h4',
  shield: 'M12 3 4 6v6c0 5 3.5 8 8 9 4.5-1 8-4 8-9V6l-8-3Z',
  download: 'M12 4v12m0 0-4-4m4 4 4-4M4 20h16',
  alert: 'M12 9v4m0 4h.01M10.3 3.9 2.4 18a2 2 0 0 0 1.7 3h15.8a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0Z',
  spark: 'M12 3v3m0 12v3M3 12h3m12 0h3M5.6 5.6l2.1 2.1m8.6 8.6 2.1 2.1m0-12.8-2.1 2.1m-8.6 8.6-2.1 2.1',
  globe: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18ZM3 12h18M12 3c2.5 2.7 3.8 5.7 3.8 9s-1.3 6.3-3.8 9c-2.5-2.7-3.8-5.7-3.8-9S9.5 5.7 12 3Z',
  users: 'M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2M9 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8ZM22 21v-2a4 4 0 0 0-3-3.9M16 3.1a4 4 0 0 1 0 7.8',
  chevron: 'm6 9 6 6 6-6',
  plus: 'M12 5v14M5 12h14',
}

function Segmented<T extends string>({ value, onChange, options, label: aria }: {
  value: T; onChange: (v: T) => void; options: [T, string][]; label: string
}) {
  return (
    <div role="radiogroup" aria-label={aria} className="inline-flex flex-wrap gap-1 p-1 rounded-xl bg-surface-100">
      {options.map(([v, text]) => (
        <button key={v} type="button" role="radio" aria-checked={value === v} onClick={() => onChange(v)}
          className={`px-3 py-1.5 rounded-lg text-sm font-medium transition ${value === v ? 'bg-white text-surface-900 shadow-card' : 'text-surface-600 hover:text-surface-900'}`}>
          {text}
        </button>
      ))}
    </div>
  )
}

function SectionTitle({ step, title, sub }: { step: string; title: string; sub: string }) {
  return (
    <div className="text-center max-w-2xl mx-auto mb-8">
      <p className="text-xs font-semibold uppercase tracking-wider text-primary-600">{step}</p>
      <h2 className="mt-2 text-2xl sm:text-3xl font-bold tracking-tight text-surface-900">{title}</h2>
      <p className="mt-2 text-surface-600">{sub}</p>
    </div>
  )
}

function CardHead({ n, title, sub, right }: { n: number; title: string; sub?: string; right?: React.ReactNode }) {
  return (
    <div className="flex flex-wrap items-start justify-between gap-3 mb-4">
      <div className="flex items-start gap-3">
        <span className="mt-0.5 w-6 h-6 shrink-0 rounded-full bg-primary-50 text-primary-700 text-xs font-bold flex items-center justify-center">{n}</span>
        <div>
          <h3 className="font-semibold text-surface-900">{title}</h3>
          {sub && <p className="text-xs text-surface-500 mt-0.5">{sub}</p>}
        </div>
      </div>
      {right}
    </div>
  )
}

// ─── Readiness quiz ─────────────────────────────────────────────────────────

const QUESTIONS: { id: string; ar: string; en: string; fixAr: string; fixEn: string }[] = [
  { id: 'tin', ar: 'هل تعرف رقم التعريف الضريبي (TIN) المكون من 10 أرقام؟', en: 'Do you know your 10-digit TIN?',
    fixAr: 'احصل على رقم التعريف الضريبي من حسابك في EmaraTax: هو معرّفك في نظام الفوترة الإلكترونية.', fixEn: 'Find your TIN in your EmaraTax account: it is your e-invoicing ID.' },
  { id: 'asp', ar: 'هل عيّنت مزود خدمة معتمد (ASP)؟', en: 'Have you appointed an Accredited Service Provider (ASP)?',
    fixAr: 'اختر مزود خدمة معتمد قبل 31 مارس 2027.', fixEn: 'Choose an accredited provider before 31 March 2027.' },
  { id: 'xml', ar: 'هل يُنتج برنامجك فواتير بصيغة PINT AE؟', en: 'Can your software produce PINT AE invoices?',
    fixAr: 'تحتاج برنامجاً يُنشئ ملف PINT AE من كل فاتورة، مثل Masaar.', fixEn: 'You need software that turns each invoice into a PINT AE file, such as Masaar.' },
  { id: 'buyer', ar: 'هل تجمع رقم التعريف الضريبي والرخصة التجارية لعملائك من الشركات؟', en: "Do you collect your business customers' TIN and trade licence?",
    fixAr: 'اطلب من عملائك الشركات رقم التعريف الضريبي والرخصة التجارية والعنوان.', fixEn: 'Ask your business customers for their TIN, trade licence and address.' },
  { id: 'credit', ar: 'هل تصدر إشعارات دائنة تشير إلى الفاتورة الأصلية وسبب التعديل؟', en: 'Do your credit notes reference the original invoice and a reason?',
    fixAr: 'كل إشعار دائن يحتاج رقم الفاتورة الأصلية ورمز السبب.', fixEn: 'Each credit note needs the original invoice number and a reason code.' },
]

function ScoreRing({ score, total }: { score: number; total: number }) {
  const c = 2 * Math.PI * 26
  const full = score === total
  return (
    <div className="relative w-16 h-16 shrink-0">
      <svg viewBox="0 0 64 64" className="w-16 h-16 -rotate-90" aria-hidden>
        <circle cx="32" cy="32" r="26" fill="none" strokeWidth="6" className="stroke-surface-200" />
        <circle cx="32" cy="32" r="26" fill="none" strokeWidth="6" strokeLinecap="round"
          className={full ? 'stroke-green-500' : 'stroke-gold-500'} strokeDasharray={c} strokeDashoffset={c * (1 - score / total)}
          style={{ transition: 'stroke-dashoffset 0.6s cubic-bezier(0.22, 1, 0.36, 1)' }} />
      </svg>
      <span className="absolute inset-0 flex items-center justify-center text-sm font-bold text-surface-900" dir="ltr">{score}/{total}</span>
    </div>
  )
}

function Quiz() {
  const { t } = useLang()
  const [big, setBig] = useState<boolean | null>(null)
  const [ans, setAns] = useState<Record<string, boolean>>({})
  const answered = QUESTIONS.filter((q) => q.id in ans).length + (big === null ? 0 : 1)
  const total = QUESTIONS.length + 1
  const score = QUESTIONS.filter((q) => ans[q.id]).length
  const done = answered === total

  const rows: { id: string; text: string; value: boolean | undefined; set: (b: boolean) => void }[] = [
    { id: 'big', text: t('هل إيراداتك السنوية أقل من 50 مليون درهم؟', 'Is your annual revenue under AED 50 million?'),
      value: big === null ? undefined : !big, set: (b) => setBig(!b) },
    ...QUESTIONS.map((q) => ({ id: q.id, text: t(q.ar, q.en), value: ans[q.id], set: (b: boolean) => setAns((a) => ({ ...a, [q.id]: b })) })),
  ]

  return (
    <section id="test" className="scroll-mt-20">
      <SectionTitle step={t('الخطوة ١', 'Step 1')} title={t('اختبار الجاهزية في دقيقة', 'The one-minute readiness test')}
        sub={t('ست إجابات بنعم أو لا تخبرك أين تقف.', 'Six yes-or-no answers tell you where you stand.')} />
      <div className={`${card} max-w-3xl mx-auto overflow-hidden`}>
        <div className="h-1 bg-surface-100">
          <div className="h-1 bg-primary-500 transition-all duration-500" style={{ width: `${(answered / total) * 100}%` }} />
        </div>
        <ol className="divide-y divide-surface-100">
          {rows.map((r, i) => (
            <li key={r.id} className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 px-5 sm:px-6 py-4">
              <span className="flex items-start gap-3 text-sm text-surface-800">
                <span className="text-surface-400 tabular-nums w-4 shrink-0" dir="ltr">{i + 1}</span>
                {r.text}
              </span>
              <div className="inline-flex p-1 rounded-xl bg-surface-100 shrink-0 self-start sm:self-auto">
                {[true, false].map((b) => (
                  <button key={String(b)} type="button" onClick={() => r.set(b)} aria-pressed={r.value === b}
                    className={`px-4 py-1.5 rounded-lg text-sm font-medium transition ${r.value === b
                      ? `bg-white shadow-card ${b ? 'text-green-700' : 'text-red-600'}`
                      : 'text-surface-500 hover:text-surface-900'}`}>
                    {b ? t('نعم', 'Yes') : t('لا', 'No')}
                  </button>
                ))}
              </div>
            </li>
          ))}
        </ol>
        {done && (
          <div className={`p-5 sm:p-6 border-t animate-slide-up ${score === QUESTIONS.length ? 'bg-green-50/60 border-green-100' : 'bg-gold-50/70 border-gold-100'}`} role="status">
            <div className="flex items-start gap-4">
              <ScoreRing score={score} total={QUESTIONS.length} />
              <div className="min-w-0">
                <p className="font-semibold text-surface-900">
                  {score === QUESTIONS.length ? t('أنت جاهز. افحص فاتورة للتأكد.', 'You look ready. Check an invoice to be sure.')
                    : t(`${QUESTIONS.length - score} أمور تحتاج إلى معالجة`, `${QUESTIONS.length - score} things to sort out`)}
                </p>
                <p className="text-sm text-surface-600 mt-1">
                  {big
                    ? t('للشركات بإيرادات 50 مليون درهم أو أكثر: كان تعيين المزود مطلوباً بحلول 30 أكتوبر 2026، والبدء في 1 يناير 2027.',
                      'With revenue of AED 50M or more, the provider was due by 30 October 2026 and e-invoicing started on 1 January 2027.')
                    : t('عيّن مزوداً معتمداً بحلول 31 مارس 2027. يبدأ إصدار الفواتير الإلكترونية في 1 يوليو 2027.',
                      'Appoint an accredited provider by 31 March 2027. E-invoicing starts on 1 July 2027.')}
                </p>
                {score < QUESTIONS.length && (
                  <ul className="mt-3 space-y-2">
                    {QUESTIONS.filter((q) => !ans[q.id]).map((q) => (
                      <li key={q.id} className="flex items-start gap-2 text-sm text-surface-800">
                        <Icon d={I.alert} className="w-4 h-4 mt-0.5 shrink-0 text-gold-600" />{t(q.fixAr, q.fixEn)}
                      </li>
                    ))}
                  </ul>
                )}
                <a href="#check" className="inline-flex items-center gap-1 mt-4 text-sm font-medium text-primary-700 hover:text-primary-800">
                  {t('الخطوة ٢: افحص فاتورة حقيقية ←', 'Step 2: check a real invoice →')}
                </a>
              </div>
            </div>
          </div>
        )}
      </div>
    </section>
  )
}

// ─── Invoice checker ────────────────────────────────────────────────────────

function PartyFields({ who, p, set, buyer }: { who: string; p: EInvoiceCheckParty; set: (p: EInvoiceCheckParty) => void; buyer?: boolean }) {
  const { t } = useLang()
  const f = (k: keyof EInvoiceCheckParty) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => set({ ...p, [k]: e.target.value })
  const id = (k: string) => `${who}-${k}`
  return (
    <div className="grid sm:grid-cols-2 gap-x-4 gap-y-3">
      <div className="sm:col-span-2">
        <label htmlFor={id('name')} className={label}>{t('الاسم القانوني', 'Legal name')}</label>
        <input id={id('name')} className={input} value={p.name} onChange={f('name')} maxLength={200} />
      </div>
      <div>
        <label htmlFor={id('tin')} className={label}>{t('رقم التعريف الضريبي (10 أرقام)', 'TIN (10 digits)')}</label>
        <input id={id('tin')} dir="ltr" inputMode="numeric" className={input} value={p.tin} onChange={f('tin')} maxLength={10} placeholder="1000000001" />
      </div>
      <div>
        <label htmlFor={id('trn')} className={label}>{t('رقم التسجيل الضريبي (15 رقماً)', 'TRN (15 digits)')}</label>
        <input id={id('trn')} dir="ltr" inputMode="numeric" className={input} value={p.trn} onChange={f('trn')} maxLength={15}
          placeholder={buyer ? t('إن وُجد', 'if registered') : t('فارغ إن لم تكن مسجلاً', 'empty if not VAT-registered')} />
      </div>
      <div>
        <label htmlFor={id('ltype')} className={label}>{t('نوع التسجيل', 'Registration type')}</label>
        <select id={id('ltype')} className={input} value={p.legal_id_type} onChange={f('legal_id_type')}>
          {LEGAL_TYPES.map(([v, ar, en]) => <option key={v} value={v}>{t(ar, en)}</option>)}
        </select>
      </div>
      <div>
        <label htmlFor={id('lid')} className={label}>{t('رقم التسجيل', 'Registration number')}</label>
        <input id={id('lid')} dir="ltr" className={input} value={p.legal_id} onChange={f('legal_id')} maxLength={200} />
      </div>
      {(p.legal_id_type === 'TL' || p.legal_id_type === 'PAS') && (
        <div className="sm:col-span-2">
          <label htmlFor={id('auth')} className={label}>
            {p.legal_id_type === 'TL' ? t('جهة إصدار الرخصة', 'Licensing authority') : t('بلد الجواز', 'Passport country')}
          </label>
          <input id={id('auth')} className={input} value={p.legal_authority} onChange={f('legal_authority')} maxLength={200} />
        </div>
      )}
      <div className="sm:col-span-2">
        <label htmlFor={id('street')} className={label}>{t('العنوان', 'Street address')}</label>
        <input id={id('street')} className={input} value={p.street} onChange={f('street')} maxLength={200} />
      </div>
      <div>
        <label htmlFor={id('city')} className={label}>{t('المدينة', 'City')}</label>
        <input id={id('city')} className={input} value={p.city} onChange={f('city')} maxLength={200} />
      </div>
      <div>
        <label htmlFor={id('emirate')} className={label}>{t('الإمارة', 'Emirate')}</label>
        <select id={id('emirate')} className={input} value={p.emirate} onChange={f('emirate')}>
          {EMIRATES.map(([v, ar, en]) => <option key={v} value={v}>{t(ar, en)}</option>)}
        </select>
      </div>
    </div>
  )
}

function ResultPanel({ result, error, busy, onExample }: {
  result: EInvoiceCheckResult | null; error: string; busy: boolean; onExample: () => void
}) {
  const { t } = useLang()

  const downloadXML = () => {
    if (!result?.xml) return
    const url = URL.createObjectURL(new Blob([result.xml], { type: 'application/xml' }))
    const a = document.createElement('a')
    a.href = url
    a.download = 'pint-ae-sample.xml'
    a.click()
    URL.revokeObjectURL(url)
  }

  const checkButton = (
    <button type="submit" form="ei-form" disabled={busy}
      className="w-full inline-flex items-center justify-center gap-2 px-5 py-3 rounded-xl bg-primary-600 text-white font-semibold shadow-card hover:bg-primary-700 transition disabled:opacity-60">
      {busy && <span className="w-4 h-4 rounded-full border-2 border-white/40 border-t-white animate-spin" aria-hidden />}
      {busy ? t('جارٍ الفحص…', 'Checking…') : result ? t('افحص مرة أخرى', 'Check again') : t('افحص الفاتورة', 'Check invoice')}
    </button>
  )

  if (!result) {
    return (
      <div className={`${card} p-6`}>
        <div className="w-11 h-11 rounded-xl bg-primary-50 text-primary-600 flex items-center justify-center">
          <Icon d={I.file} />
        </div>
        <h3 className="mt-4 font-semibold text-surface-900">{t('ستظهر النتيجة هنا', 'Your result appears here')}</h3>
        <p className="mt-1 text-sm text-surface-600">{t('نفحص فاتورتك وفق قواعد PINT AE الرسمية:', 'We check your invoice against the official PINT AE rules:')}</p>
        <ul className="mt-3 space-y-2 text-sm text-surface-700">
          {[
            t('كل الحقول الإلزامية للبائع والمشتري', 'Every required seller and buyer field'),
            t('نوع المستند الصحيح (380، 480، 381، 81)', 'The right document type (380, 480, 381, 81)'),
            t('آخر موعد لإصدار الفاتورة', 'The last day to issue it'),
            t('المجاميع وضريبة القيمة المضافة', 'Totals and VAT'),
          ].map((s) => (
            <li key={s} className="flex items-start gap-2"><Icon d={I.check} className="w-4 h-4 mt-0.5 shrink-0 text-green-600" />{s}</li>
          ))}
        </ul>
        <div className="mt-6 space-y-2">
          {checkButton}
          <button type="button" onClick={onExample}
            className="w-full px-5 py-2.5 rounded-xl border border-surface-200 text-sm font-medium text-surface-700 hover:bg-surface-50 transition">
            {t('جرّب بفاتورة مثال', 'Try it with an example invoice')}
          </button>
        </div>
        {error && <p className="mt-3 text-sm text-red-600" role="alert">{error}</p>}
      </div>
    )
  }

  const ready = result.in_scope && result.ready
  return (
    <div className={`${card} overflow-hidden animate-scale-in`} role="status" aria-live="polite">
      <div className={`px-6 py-5 ${!result.in_scope ? 'bg-surface-50' : ready ? 'bg-green-50' : 'bg-gold-50'}`}>
        <div className="flex items-center gap-3">
          <span className={`w-10 h-10 rounded-full flex items-center justify-center shrink-0 ${!result.in_scope ? 'bg-surface-200 text-surface-600' : ready ? 'bg-green-500 text-white' : 'bg-gold-500 text-white'}`}>
            <Icon d={ready || !result.in_scope ? I.check : I.alert} />
          </span>
          <div>
            <p className="font-semibold text-surface-900">
              {!result.in_scope ? t('لا حاجة لفاتورة إلكترونية', 'No e-invoice needed')
                : ready ? t('جاهزة للفوترة الإلكترونية', 'Ready for e-invoicing')
                : t(`${result.missing.length} نقاط ناقصة`, `${result.missing.length} ${result.missing.length === 1 ? 'thing' : 'things'} missing`)}
            </p>
            <p className="text-xs text-surface-600">
              {!result.in_scope ? t('أصدر فاتورتك الضريبية المعتادة.', 'Issue your normal tax invoice.') : `${result.document_name} · ${result.document_type}`}
            </p>
          </div>
        </div>
      </div>

      {result.in_scope && (
        <div className="px-6 py-5 space-y-5">
          <dl className="grid grid-cols-2 gap-3 text-sm">
            <div className="rounded-xl bg-surface-50 p-3">
              <dt className="text-xs text-surface-500 flex items-center gap-1"><Icon d={I.clock} className="w-3.5 h-3.5" />{t('أصدرها قبل', 'Issue by')}</dt>
              <dd className="mt-1 font-semibold text-surface-900" dir="ltr">{result.issue_by}</dd>
            </div>
            <div className="rounded-xl bg-surface-50 p-3">
              <dt className="text-xs text-surface-500">{t('الإجمالي', 'Total')}</dt>
              <dd className="mt-1 font-semibold text-surface-900" dir="ltr">AED {aed(result.total)}</dd>
            </div>
          </dl>
          <p className="text-xs text-surface-500 -mt-2" dir="ltr">
            Net AED {aed(result.net)} · VAT AED {aed(result.vat)}
          </p>

          {result.missing.length > 0 && (
            <div>
              <p className="text-sm font-medium text-surface-900">{t('ما ينقص فاتورتك', 'What your invoice lacks')}</p>
              <ul className="mt-2 space-y-1.5" dir="ltr">
                {result.missing.map((m) => (
                  <li key={m} className="flex items-start gap-2 text-sm text-surface-700">
                    <Icon d={I.x} className="w-4 h-4 mt-0.5 shrink-0 text-red-500" />{m}
                  </li>
                ))}
              </ul>
            </div>
          )}

          {result.xml && (
            <button type="button" onClick={downloadXML}
              className="w-full inline-flex items-center justify-center gap-2 px-4 py-2.5 rounded-xl border border-green-200 bg-green-50 text-sm font-medium text-green-800 hover:bg-green-100 transition">
              <Icon d={I.download} className="w-4 h-4" />{t('تنزيل ملف PINT AE التجريبي', 'Download the sample PINT AE file')}
            </button>
          )}
        </div>
      )}

      <div className="px-6 pb-6 space-y-4">
        {result.notes.length > 0 && (
          <ul className="space-y-1 text-xs text-surface-500" dir="ltr">
            {result.notes.map((n) => <li key={n}>· {n}</li>)}
          </ul>
        )}
        {checkButton}
        {error && <p className="text-sm text-red-600" role="alert">{error}</p>}
        <div className="rounded-xl bg-primary-50 p-4 text-sm text-surface-800">
          <p className="font-medium text-primary-900">{t('Masaar يفعل هذا تلقائياً', 'Masaar does this for you')}</p>
          <p className="mt-1 text-surface-700">
            {t('يُنشئ ملف PINT AE من كل فاتورة تصدرها، ويحدد نوع المستند والموعد النهائي.',
              'It builds the PINT AE file from every invoice you issue and works out the document type and deadline.')}
          </p>
          <a href="#start" className="inline-block mt-2 font-medium text-primary-700 hover:text-primary-800">{t('ابدأ الآن ←', 'Get started →')}</a>
        </div>
      </div>
    </div>
  )
}

function Checker() {
  const { t } = useLang()
  const [kind, setKind] = useState<'invoice' | 'credit_note'>('invoice')
  const [seller, setSeller] = useState<EInvoiceCheckParty>(emptyParty)
  const [buyer, setBuyer] = useState<EInvoiceCheckParty>(emptyParty)
  const [buyerKind, setBuyerKind] = useState<BuyerKind>('business')
  const [lines, setLines] = useState<Line[]>([emptyLine()])
  const [issueDate, setIssueDate] = useState(today)
  const [dueDate, setDueDate] = useState('')
  const [iban, setIban] = useState('')
  const [exemption, setExemption] = useState('')
  const [preceding, setPreceding] = useState('')
  const [reason, setReason] = useState('DL8.61.1.A')
  const [result, setResult] = useState<EInvoiceCheckResult | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const panel = useRef<HTMLDivElement>(null)

  const hasExempt = lines.some((l) => l.vat_category === 'exempt')
  const totals = useMemo(() => {
    const net = lines.reduce((s, l) => s + (Number(l.quantity) || 0) * (Number(l.unit_price) || 0), 0)
    const vat = lines.reduce((s, l) => s + (l.vat_category === 'standard' ? (Number(l.quantity) || 0) * (Number(l.unit_price) || 0) * 0.05 : 0), 0)
    return { net, vat, total: net + vat }
  }, [lines])

  const example = () => {
    setKind('invoice')
    setSeller({ name: 'Example Realty LLC', tin: '1000000001', trn: '100000000000003', legal_id: '123456', legal_id_type: 'TL',
      legal_authority: 'Dubai Department of Economy and Tourism', street: 'Office 1, Example Tower, Business Bay', city: 'Dubai', emirate: 'DXB' })
    setBuyer({ name: 'Buyer Trading LLC', tin: '1000000002', trn: '', legal_id: '654321', legal_id_type: 'TL',
      legal_authority: '', street: 'Warehouse 7, Industrial Area 2', city: 'Sharjah', emirate: 'SHJ' })
    setBuyerKind('business')
    setLines([{ description: 'Brokerage commission, office lease', quantity: '1', unit_price: '25000', vat_category: 'standard' }])
    setIssueDate(today())
    setDueDate('')
    setIban('')
    setResult(null)
    document.getElementById('check')?.scrollIntoView({ behavior: 'smooth', block: 'start' })
  }

  const check = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError('')
    const body: EInvoiceCheckRequest = {
      kind, issue_date: issueDate, due_date: dueDate, seller,
      buyer: { ...buyer, individual: buyerKind === 'individual', no_participant_id: buyerKind === 'not_yet' },
      lines: lines.map((l) => ({ description: l.description, quantity: Number(l.quantity) || 0, unit_price: Number(l.unit_price) || 0, vat_category: l.vat_category })),
      iban, exemption_code: hasExempt ? exemption : '', preceding_number: kind === 'credit_note' ? preceding : '',
      credit_reason: kind === 'credit_note' ? reason : '', include_xml: true,
    }
    try {
      setResult(await api.public.einvoiceCheck(body))
      // On a phone the result sits below the form: bring it into view.
      if (window.matchMedia('(max-width: 1023px)').matches) {
        setTimeout(() => panel.current?.scrollIntoView({ behavior: 'smooth', block: 'start' }), 50)
      }
    } catch (err) {
      setResult(null)
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }

  const setLine = (i: number, k: keyof Line, v: string) => setLines(lines.map((l, j) => (j === i ? { ...l, [k]: v } : l)))

  return (
    <section id="check" className="scroll-mt-20">
      <SectionTitle step={t('الخطوة ٢', 'Step 2')} title={t('افحص فاتورة حقيقية', 'Check a real invoice')}
        sub={t('نطبّق قواعد PINT AE نفسها التي يستخدمها Masaar. لا نحفظ شيئاً.', 'We run the same PINT AE rules Masaar uses. Nothing is stored.')} />

      <div className="grid lg:grid-cols-3 gap-6 items-start">
        <form id="ei-form" onSubmit={check} className="lg:col-span-2 space-y-4">
          <div className={`${card} p-5 sm:p-6`}>
            <CardHead n={1} title={t('المستند', 'Document')} right={
              // On small screens the result panel (with its example button) sits below the whole form.
              <button type="button" onClick={example}
                className="lg:hidden text-xs font-medium px-3 py-1.5 rounded-lg border border-surface-200 text-surface-700 hover:bg-surface-50">
                {t('جرّب بمثال', 'Try an example')}
              </button>
            } />
            <div className="flex flex-wrap items-end gap-4">
              <div>
                <span className={label}>{t('النوع', 'Type')}</span>
                <Segmented value={kind} onChange={setKind} label={t('نوع المستند', 'Document type')}
                  options={[['invoice', t('فاتورة', 'Invoice')], ['credit_note', t('إشعار دائن', 'Credit note')]]} />
              </div>
              <div>
                <label htmlFor="ei-issue" className={label}>{t('تاريخ الإصدار', 'Issue date')}</label>
                <input id="ei-issue" type="date" className={input} value={issueDate} onChange={(e) => setIssueDate(e.target.value)} required />
              </div>
              {kind === 'invoice' && (
                <div>
                  <label htmlFor="ei-due" className={label}>{t('تاريخ الاستحقاق', 'Due date')}</label>
                  <input id="ei-due" type="date" className={input} value={dueDate} onChange={(e) => setDueDate(e.target.value)} />
                </div>
              )}
            </div>
            {kind === 'credit_note' && (
              <div className="grid sm:grid-cols-2 gap-4 mt-4">
                <div>
                  <label htmlFor="ei-prec" className={label}>{t('رقم الفاتورة الأصلية', 'Original invoice number')}</label>
                  <input id="ei-prec" dir="ltr" className={input} value={preceding} onChange={(e) => setPreceding(e.target.value)} maxLength={200} />
                </div>
                <div>
                  <label htmlFor="ei-reason" className={label}>{t('السبب', 'Reason')}</label>
                  <select id="ei-reason" className={input} value={reason} onChange={(e) => setReason(e.target.value)}>
                    {CREDIT_REASONS.map(([v, ar, en]) => <option key={v} value={v}>{t(ar, en)}</option>)}
                  </select>
                </div>
              </div>
            )}
          </div>

          <div className={`${card} p-5 sm:p-6`}>
            <CardHead n={2} title={t('البائع', 'Seller')} sub={t('شركتك', 'Your company')} />
            <PartyFields who="seller" p={seller} set={setSeller} />
            {kind === 'invoice' && (
              <div className="mt-3">
                <label htmlFor="ei-iban" className={label}>IBAN</label>
                <input id="ei-iban" dir="ltr" className={input} value={iban} onChange={(e) => setIban(e.target.value)} maxLength={34} placeholder="AE07 0331 2345 6789 0123 456" />
              </div>
            )}
          </div>

          <div className={`${card} p-5 sm:p-6`}>
            <CardHead n={3} title={t('المشتري', 'Buyer')} sub={t('عميلك', 'Your customer')} />
            <div className="mb-4">
              <Segmented value={buyerKind} onChange={setBuyerKind} label={t('نوع المشتري', 'Buyer type')}
                options={[
                  ['business', t('شركة في الفوترة الإلكترونية', 'Business on e-invoicing')],
                  ['not_yet', t('شركة ليست بعد', 'Business, not on it yet')],
                  ['individual', t('فرد', 'Individual')],
                ]} />
            </div>
            {buyerKind === 'individual'
              ? <p className="text-sm text-surface-600 rounded-xl bg-surface-50 p-4">{t('المبيعات للأفراد خارج نطاق الفوترة الإلكترونية حالياً.', 'Sales to individuals are outside e-invoicing for now.')}</p>
              : <PartyFields who="buyer" p={buyer} set={setBuyer} buyer />}
          </div>

          <div className={`${card} p-5 sm:p-6`}>
            <CardHead n={4} title={t('البنود', 'Lines')} />
            <div className="hidden sm:grid grid-cols-12 gap-2 px-1 mb-1.5 text-xs font-medium text-surface-500">
              <span className="col-span-5">{t('الوصف', 'Description')}</span>
              <span className="col-span-2">{t('الكمية', 'Qty')}</span>
              <span className="col-span-2">{t('السعر (درهم)', 'Price (AED)')}</span>
              <span className="col-span-3">{t('ضريبة القيمة المضافة', 'VAT')}</span>
            </div>
            <div className="space-y-3 sm:space-y-2">
              {lines.map((l, i) => (
                <div key={i} className="grid grid-cols-12 gap-2 items-center rounded-xl sm:rounded-none bg-surface-50 sm:bg-transparent p-3 sm:p-0">
                  <input aria-label={t('الوصف', 'Description')} placeholder={t('الوصف', 'Description')} className={`${input} col-span-12 sm:col-span-5`}
                    value={l.description} onChange={(e) => setLine(i, 'description', e.target.value)} maxLength={500} />
                  <input aria-label={t('الكمية', 'Qty')} type="number" min="0" step="any" className={`${input} col-span-3 sm:col-span-2`}
                    value={l.quantity} onChange={(e) => setLine(i, 'quantity', e.target.value)} />
                  <input aria-label={t('السعر (درهم)', 'Price (AED)')} placeholder="0.00" type="number" min="0" step="any" className={`${input} col-span-4 sm:col-span-2`}
                    value={l.unit_price} onChange={(e) => setLine(i, 'unit_price', e.target.value)} />
                  <select aria-label={t('ضريبة القيمة المضافة', 'VAT')} className={`${input} ${lines.length > 1 ? 'col-span-4 sm:col-span-2' : 'col-span-5 sm:col-span-3'}`}
                    value={l.vat_category} onChange={(e) => setLine(i, 'vat_category', e.target.value)}>
                    {CATEGORIES.map(([v, ar, en]) => <option key={v} value={v}>{t(ar, en)}</option>)}
                  </select>
                  {lines.length > 1 && (
                    <button type="button" onClick={() => setLines(lines.filter((_, j) => j !== i))} aria-label={t('حذف البند', 'Remove line')}
                      className="col-span-1 h-10 flex items-center justify-center rounded-lg text-surface-400 hover:text-red-600 hover:bg-red-50 transition">
                      <Icon d={I.x} className="w-4 h-4" />
                    </button>
                  )}
                </div>
              ))}
            </div>
            <div className="mt-3 flex flex-wrap items-center justify-between gap-3">
              {lines.length < 50 ? (
                <button type="button" onClick={() => setLines([...lines, emptyLine()])}
                  className="inline-flex items-center gap-1 text-sm font-medium text-primary-600 hover:text-primary-700">
                  <Icon d={I.plus} className="w-4 h-4" />{t('إضافة بند', 'Add line')}
                </button>
              ) : <span />}
              <p className="text-sm text-surface-600" dir="ltr">
                Net {aed(totals.net)} · VAT {aed(totals.vat)} · <span className="font-semibold text-surface-900">AED {aed(totals.total)}</span>
              </p>
            </div>
            {hasExempt && (
              <div className="mt-4 max-w-sm">
                <label htmlFor="ei-vatex" className={label}>{t('رمز سبب الإعفاء (من مزودك)', 'Exemption reason code (from your provider)')}</label>
                <input id="ei-vatex" dir="ltr" className={input} value={exemption} onChange={(e) => setExemption(e.target.value)} maxLength={200} />
              </div>
            )}
          </div>
        </form>

        <div ref={panel} className="lg:sticky lg:top-24 scroll-mt-20">
          <ResultPanel result={result} error={error} busy={busy} onExample={example} />
        </div>
      </div>
    </section>
  )
}

// ─── Page ───────────────────────────────────────────────────────────────────

function Deadlines() {
  const { t } = useLang()
  // The countdown renders after mount so the server and browser agree on the HTML.
  const [now, setNow] = useState<number | null>(null)
  useEffect(() => setNow(Date.now()), [])
  const appoint = now === null ? null : daysUntil(APPOINT_BY, now)
  const live = now === null ? null : daysUntil(GO_LIVE, now)
  const progress = now === null ? 0 : Math.min(100, Math.max(0, ((now - ANNOUNCED.getTime()) / (GO_LIVE.getTime() - ANNOUNCED.getTime())) * 100))

  return (
    <div className={`${card} shadow-pop p-6 sm:p-7`}>
      <div className="flex items-center justify-between">
        <p className="text-xs font-semibold uppercase tracking-wider text-surface-500">{t('الإيرادات أقل من 50 مليون درهم', 'Revenue under AED 50M')}</p>
        <span className="inline-flex items-center gap-1.5 text-xs font-medium text-red-600">
          <span className="w-1.5 h-1.5 rounded-full bg-red-500 animate-pulse" />{t('العد التنازلي', 'Counting down')}
        </span>
      </div>
      <p className="mt-4 text-6xl font-bold tracking-tight text-surface-900 tabular-nums" dir="ltr">{live ?? '—'}</p>
      <p className="text-sm text-surface-600">{t('يوماً حتى تصبح الفوترة الإلكترونية إلزامية', 'days until e-invoicing is mandatory')}</p>
      <div className="mt-5 h-2 rounded-full bg-surface-100 overflow-hidden">
        <div className="h-2 rounded-full bg-gradient-to-r from-primary-400 to-primary-600 transition-all duration-700" style={{ width: `${progress}%` }} />
      </div>

      <ol className="mt-6 space-y-4">
        {[
          { date: t('31 مارس 2027', '31 Mar 2027'), what: t('عيّن مزود خدمة معتمداً', 'Appoint an accredited provider'), days: appoint },
          { date: t('1 يوليو 2027', '1 Jul 2027'), what: t('ابدأ إصدار الفواتير الإلكترونية', 'Start issuing e-invoices'), days: live },
        ].map((s) => (
          <li key={s.what} className="flex items-start gap-3">
            <span className="mt-1 w-2.5 h-2.5 rounded-full ring-4 ring-primary-100 bg-primary-500 shrink-0" />
            <div className="flex-1 min-w-0">
              <p className="text-sm font-medium text-surface-900">{s.what}</p>
              <p className="text-xs text-surface-500">{s.date}</p>
            </div>
            <span className="text-xs font-semibold text-primary-700 bg-primary-50 rounded-full px-2.5 py-1 tabular-nums" dir="ltr">
              {s.days ?? '—'} {t('يوماً', 'days')}
            </span>
          </li>
        ))}
      </ol>

      <div className="mt-6 flex items-start gap-2.5 rounded-xl bg-red-50 border border-red-100 p-3.5">
        <Icon d={I.alert} className="w-4 h-4 mt-0.5 shrink-0 text-red-600" />
        <p className="text-xs text-red-900 leading-relaxed">
          {t('الغرامات: 5,000 درهم شهرياً دون مزود (حتى 50,000 سنوياً)، و100 درهم عن كل فاتورة إلكترونية لم تُصدر.',
            'Penalties: AED 5,000 a month without a provider (up to 50,000 a year), plus AED 100 for each e-invoice not issued.')}
        </p>
      </div>
    </div>
  )
}

export function EInvoiceChecker() {
  const { lang, setLang, t } = useLang()

  return (
    <div className="min-h-screen bg-surface-50 text-surface-900">
      <header className="sticky top-0 z-30 bg-white/80 backdrop-blur border-b border-surface-200/70">
        <div className="max-w-6xl mx-auto h-16 px-4 sm:px-6 flex items-center justify-between">
          <Link href="/" className="flex items-center gap-2" aria-label="Masaar">
            <span className="w-8 h-8 rounded-lg bg-primary-600 text-white font-bold flex items-center justify-center">M</span>
            <span className="font-semibold">Masaar</span>
          </Link>
          <nav className="hidden md:flex items-center gap-6 text-sm text-surface-600">
            <a href="#test" className="hover:text-surface-900">{t('اختبار الجاهزية', 'Readiness test')}</a>
            <a href="#check" className="hover:text-surface-900">{t('فحص الفاتورة', 'Invoice check')}</a>
            <a href="#faq" className="hover:text-surface-900">{t('أسئلة', 'Questions')}</a>
            <Link href="/help/e-invoicing" className="hover:text-surface-900">{t('الدليل', 'Guide')}</Link>
          </nav>
          <div className="flex items-center gap-2">
            <button type="button" onClick={() => setLang(lang === 'ar' ? 'en' : 'ar')}
              className="text-xs font-medium px-2.5 py-1.5 rounded-lg border border-surface-200 text-surface-600 hover:bg-surface-50">
              {lang === 'ar' ? 'EN' : 'عربي'}
            </button>
            <Link href="/login" className="text-sm font-medium px-3 py-1.5 rounded-lg text-surface-700 hover:bg-surface-100">
              {t('تسجيل الدخول', 'Sign in')}
            </Link>
          </div>
        </div>
      </header>

      <main>
        {/* Hero */}
        <section className="relative overflow-hidden">
          <div aria-hidden className="absolute inset-0 bg-gradient-to-b from-primary-50 via-primary-50/40 to-surface-50" />
          <div aria-hidden className="absolute -top-40 end-[-10rem] w-[36rem] h-[36rem] rounded-full bg-primary-200/40 blur-3xl" />
          <div aria-hidden className="absolute inset-0 opacity-[0.35] [background-image:radial-gradient(rgb(99_102_241/0.18)_1px,transparent_1px)] [background-size:22px_22px] [mask-image:linear-gradient(to_bottom,black,transparent)]" />
          <div className="relative max-w-6xl mx-auto px-4 sm:px-6 pt-14 pb-16 sm:pt-20 sm:pb-24 grid lg:grid-cols-12 gap-10 lg:gap-12 items-center">
            <div className="lg:col-span-7">
              <span className="inline-flex items-center gap-2 rounded-full bg-white/80 border border-primary-100 px-3 py-1 text-xs font-medium text-primary-700 shadow-card">
                <Icon d={I.spark} className="w-3.5 h-3.5" />{t('مجاني · بدون تسجيل · لا نحفظ شيئاً', 'Free · no sign-up · nothing stored')}
              </span>
              <h1 className="mt-5 text-4xl sm:text-5xl lg:text-[3.4rem] font-bold tracking-tight leading-[1.1]">
                {t('هل فواتيرك ', 'Are your invoices ')}
                <span className="bg-gradient-to-r from-primary-600 to-primary-400 bg-clip-text text-transparent">{t('جاهزة', 'ready')}</span>
                {t(' للفوترة الإلكترونية في الإمارات؟', ' for UAE e-invoicing?')}
              </h1>
              <p className="mt-5 text-lg text-surface-600 max-w-xl leading-relaxed">
                {t('من 1 يوليو 2027، يجب على معظم الشركات في الإمارات إرسال فواتيرها إلكترونياً عبر مزود معتمد. اعرف ما ينقص فواتيرك في دقيقتين.',
                  'From 1 July 2027, most UAE businesses must send invoices electronically through an accredited provider. Find out what your invoices are missing in two minutes.')}
              </p>
              <div className="mt-8 flex flex-wrap gap-3">
                <a href="#check" className="inline-flex items-center gap-2 px-6 py-3 rounded-xl bg-primary-600 text-white font-semibold shadow-pop hover:bg-primary-700 transition">
                  <Icon d={I.file} className="w-4 h-4" />{t('افحص فاتورة', 'Check an invoice')}
                </a>
                <a href="#test" className="inline-flex items-center gap-2 px-6 py-3 rounded-xl bg-white border border-surface-200 font-semibold text-surface-800 hover:bg-surface-50 transition">
                  {t('اختبار في دقيقة', 'Take the 1-minute test')}
                </a>
              </div>
              <ul className="mt-8 flex flex-wrap gap-x-6 gap-y-2 text-sm text-surface-600">
                {[
                  t('قواعد وزارة المالية (الإصدار 2.1)', 'Ministry of Finance rules (v2.1)'),
                  t('ملف PINT AE جاهز', 'PINT AE file included'),
                  t('بالعربية والإنجليزية', 'Arabic and English'),
                ].map((s) => (
                  <li key={s} className="flex items-center gap-1.5"><Icon d={I.check} className="w-4 h-4 text-green-600" />{s}</li>
                ))}
              </ul>
            </div>
            <div className="lg:col-span-5">
              <Deadlines />
            </div>
          </div>
        </section>

        <div className="max-w-6xl mx-auto px-4 sm:px-6 space-y-20 sm:space-y-24 pb-20">
          {/* How it works */}
          <section className="grid sm:grid-cols-3 gap-4 -mt-4">
            {[
              { icon: I.shield, ar: 'اعرف موقفك', en: 'Know where you stand', dAr: 'ست أسئلة تكشف ما ينقصك قبل الموعد.', dEn: 'Six questions show what you lack before the deadline.' },
              { icon: I.file, ar: 'افحص فاتورة', en: 'Check an invoice', dAr: 'نطبق قواعد PINT AE على فاتورة حقيقية.', dEn: 'We run the PINT AE rules on a real invoice.' },
              { icon: I.download, ar: 'أصلح ونزّل', en: 'Fix and download', dAr: 'قائمة دقيقة بما ينقص، وملف PINT AE عند الاكتمال.', dEn: 'An exact list of gaps, and a PINT AE file when complete.' },
            ].map((s) => (
              <div key={s.en} className={`${card} p-5 flex items-start gap-4`}>
                <span className="w-10 h-10 rounded-xl bg-primary-50 text-primary-600 flex items-center justify-center shrink-0"><Icon d={s.icon} /></span>
                <div>
                  <p className="font-semibold">{t(s.ar, s.en)}</p>
                  <p className="text-sm text-surface-600 mt-0.5">{t(s.dAr, s.dEn)}</p>
                </div>
              </div>
            ))}
          </section>

          <Quiz />
          <Checker />

          {/* Call to action */}
          <section id="start" className="relative overflow-hidden rounded-3xl bg-gradient-to-br from-primary-600 via-primary-700 to-primary-900 text-white p-8 sm:p-12 scroll-mt-20">
            <div aria-hidden className="absolute -bottom-24 end-[-6rem] w-80 h-80 rounded-full bg-white/10 blur-2xl" />
            <div className="relative grid lg:grid-cols-2 gap-10 items-center">
              <div>
                <h2 className="text-3xl font-bold tracking-tight">{t('كن جاهزاً قبل الموعد مع Masaar', 'Be ready before the deadline with Masaar')}</h2>
                <p className="mt-3 text-primary-100 max-w-md">
                  {t('نظام إدارة علاقات العملاء للوسطاء ومديري العقارات في الإمارات، مع الفوترة الإلكترونية مدمجة.',
                    'The CRM for UAE brokers and property managers, with e-invoicing built in.')}
                </p>
                <div className="mt-7 flex flex-wrap gap-3">
                  {SIGNUP_ENABLED && (
                    <Link href="/signup" className="px-5 py-3 rounded-xl bg-white text-primary-800 font-semibold hover:bg-primary-50 transition">{t('ابدأ مجاناً', 'Start free')}</Link>
                  )}
                  <a href={BOOK_A_CALL} target="_blank" rel="noopener noreferrer"
                    className={`px-5 py-3 rounded-xl font-semibold transition ${SIGNUP_ENABLED ? 'border border-white/40 hover:bg-white/10' : 'bg-white text-primary-800 hover:bg-primary-50'}`}>
                    {t('احجز مكالمة', 'Book a call')}
                  </a>
                  <Link href="/help/e-invoicing" className="px-5 py-3 rounded-xl border border-white/40 font-semibold hover:bg-white/10 transition">{t('اقرأ الدليل', 'Read the guide')}</Link>
                </div>
              </div>
              <ul className="grid sm:grid-cols-2 gap-3">
                {[
                  { icon: I.file, ar: 'ملف PINT AE لكل فاتورة تلقائياً', en: 'A PINT AE file for every invoice, automatically' },
                  { icon: I.clock, ar: 'نوع المستند والموعد النهائي لكل فاتورة', en: 'The document type and deadline for each invoice' },
                  { icon: I.users, ar: 'العملاء والعقارات والإيجارات وواتساب معاً', en: 'Leads, properties, rentals and WhatsApp together' },
                  { icon: I.globe, ar: 'مفتوح المصدر: بياناتك ملكك', en: 'Open source: your data stays yours' },
                ].map((f) => (
                  <li key={f.en} className="rounded-2xl bg-white/10 border border-white/15 p-4">
                    <Icon d={f.icon} className="w-5 h-5 text-primary-100" />
                    <p className="mt-2 text-sm font-medium">{t(f.ar, f.en)}</p>
                  </li>
                ))}
              </ul>
            </div>
          </section>

          {/* FAQ */}
          <section id="faq" className="scroll-mt-20">
            <SectionTitle step={t('أسئلة', 'Questions')} title={t('أسئلة شائعة', 'Common questions')}
              sub={t('ما تحتاج معرفته عن الفوترة الإلكترونية في الإمارات.', 'What you need to know about UAE e-invoicing.')} />
            <div className="grid md:grid-cols-2 gap-4 max-w-5xl mx-auto">
              {[
                ['من يجب عليه الفوترة الإلكترونية؟', 'Who has to e-invoice?',
                  'الشركات في الإمارات التي تصدر فواتير لشركات أخرى أو للجهات الحكومية. المبيعات للأفراد خارج النطاق حالياً.',
                  'Businesses in the UAE invoicing other businesses or government. Sales to individuals are outside it for now.'],
                ['ما هو PINT AE؟', 'What is PINT AE?',
                  'الصيغة الإماراتية الرسمية للفاتورة الإلكترونية، مبنية على معيار Peppol.',
                  'The official UAE e-invoice format, based on the Peppol standard.'],
                ['ما هو مزود الخدمة المعتمد (ASP)؟', 'What is an Accredited Service Provider (ASP)?',
                  'شركة معتمدة من وزارة المالية ترسل فواتيرك الإلكترونية إلى المشتري وإلى الهيئة الاتحادية للضرائب.',
                  'A company accredited by the Ministry of Finance that delivers your e-invoices to the buyer and the Federal Tax Authority.'],
                ['هل يحل Masaar محل مزود الخدمة؟', 'Does Masaar replace the provider?',
                  'لا. Masaar يُنشئ الفاتورة الإلكترونية الصحيحة، ومزودك المعتمد يرسلها.',
                  'No. Masaar creates the correct e-invoice, and your accredited provider delivers it.'],
              ].map(([qa, qe, aa, ae]) => (
                <details key={qe} className={`${card} group p-5 open:shadow-card-hover transition`}>
                  <summary className="flex items-center justify-between gap-4 font-medium cursor-pointer list-none [&::-webkit-details-marker]:hidden">
                    {t(qa, qe)}
                    <Icon d={I.chevron} className="w-4 h-4 shrink-0 text-surface-400 transition group-open:rotate-180" />
                  </summary>
                  <p className="text-sm text-surface-600 mt-3 leading-relaxed">{t(aa, ae)}</p>
                </details>
              ))}
            </div>
          </section>
        </div>
      </main>

      <footer className="border-t border-surface-200 bg-white">
        <div className="max-w-6xl mx-auto px-4 sm:px-6 py-8 flex flex-col sm:flex-row gap-4 items-start sm:items-center justify-between text-sm text-surface-500">
          <p>{t('تطبق هذه الأداة إرشادات وزارة المالية للفوترة الإلكترونية (الإصدار 2.1) ولا تُعد استشارة ضريبية.',
            'This tool follows the Ministry of Finance e-invoicing guidelines (v2.1). It is not tax advice.')}</p>
          <div className="flex gap-5">
            <Link href="/help" className="hover:text-surface-900">{t('المساعدة', 'Help')}</Link>
            <Link href="/terms" className="hover:text-surface-900">{t('الشروط', 'Terms')}</Link>
            <Link href="/privacy" className="hover:text-surface-900">{t('الخصوصية', 'Privacy')}</Link>
            <Link href="/login" className="hover:text-surface-900">{t('تسجيل الدخول', 'Sign in')}</Link>
          </div>
        </div>
      </footer>
    </div>
  )
}
