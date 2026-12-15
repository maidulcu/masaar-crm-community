'use client'
import Link from 'next/link'
import { useEffect, useMemo, useState } from 'react'
import { useLang } from '@/context/LangContext'
import { api, type EInvoiceCheckRequest, type EInvoiceCheckResult, type EInvoiceCheckParty } from '@/lib/api'

// Public page: the free UAE e-invoicing checker. The checks run on the server with the same
// PINT AE rules Masaar uses for its own e-invoices (internal/einvoice); nothing is stored.

const SIGNUP_ENABLED = process.env.NEXT_PUBLIC_SIGNUP_ENABLED !== 'false'
const BOOK_A_CALL = 'https://cal.com/masaar/demo'

// Ministerial Decision 243 of 2025 as amended: businesses under AED 50M.
const APPOINT_BY = new Date('2027-03-31T23:59:59+04:00')
const GO_LIVE = new Date('2027-07-01T00:00:00+04:00')

const EMIRATES: [string, string, string][] = [
  ['DXB', 'دبي', 'Dubai'], ['AUH', 'أبوظبي', 'Abu Dhabi'], ['SHJ', 'الشارقة', 'Sharjah'], ['AJM', 'عجمان', 'Ajman'],
  ['RAK', 'رأس الخيمة', 'Ras Al Khaimah'], ['FUJ', 'الفجيرة', 'Fujairah'], ['UAQ', 'أم القيوين', 'Umm Al Quwain'],
]
const LEGAL_TYPES: [string, string, string][] = [
  ['TL', 'رخصة تجارية', 'Trade licence'], ['EID', 'هوية إماراتية', 'Emirates ID'],
  ['PAS', 'جواز سفر', 'Passport'], ['CD', 'قرار مجلس الوزراء', 'Cabinet decision'],
]
const CATEGORIES: [string, string, string][] = [
  ['standard', 'خاضع للنسبة الأساسية 5%', 'Standard rated 5%'], ['zero_rated', 'خاضع لنسبة صفر', 'Zero rated'],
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
// Today in the visitor's own time zone (toISOString would give the UTC date, a day off early in the UAE morning).
const today = () => {
  const d = new Date()
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

function daysUntil(d: Date, now: number) {
  return Math.max(0, Math.ceil((d.getTime() - now) / 86_400_000))
}

const input = 'w-full rounded-lg border border-surface-200 bg-white px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-primary-500'
const label = 'block text-xs font-medium text-surface-600 mb-1'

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

function Quiz() {
  const { t } = useLang()
  const [big, setBig] = useState<boolean | null>(null)
  const [ans, setAns] = useState<Record<string, boolean>>({})
  const answered = QUESTIONS.filter((q) => q.id in ans).length
  const score = QUESTIONS.filter((q) => ans[q.id]).length
  const done = answered === QUESTIONS.length && big !== null

  const yesNo = (v: boolean | undefined, set: (b: boolean) => void) => (
    <div className="flex gap-2 shrink-0">
      {[true, false].map((b) => (
        <button key={String(b)} type="button" onClick={() => set(b)} aria-pressed={v === b}
          className={`px-3 py-1.5 rounded-lg text-sm border ${v === b ? 'bg-primary-600 text-white border-primary-600' : 'bg-white border-surface-200 text-surface-700 hover:bg-surface-50'}`}>
          {b ? t('نعم', 'Yes') : t('لا', 'No')}
        </button>
      ))}
    </div>
  )

  return (
    <section className="bg-white rounded-2xl border border-surface-200 p-6 space-y-4">
      <div>
        <h2 className="text-lg font-semibold text-surface-900">{t('١. اختبار الجاهزية (دقيقة واحدة)', '1. Readiness test (one minute)')}</h2>
        <p className="text-sm text-surface-500">{t('ست إجابات بنعم أو لا.', 'Six yes-or-no answers.')}</p>
      </div>
      <ol className="space-y-3">
        <li className="flex items-center justify-between gap-4">
          <span className="text-sm text-surface-800">{t('هل إيراداتك السنوية أقل من 50 مليون درهم؟', 'Is your annual revenue under AED 50 million?')}</span>
          {yesNo(big === null ? undefined : !big, (b) => setBig(!b))}
        </li>
        {QUESTIONS.map((q) => (
          <li key={q.id} className="flex items-center justify-between gap-4">
            <span className="text-sm text-surface-800">{t(q.ar, q.en)}</span>
            {yesNo(ans[q.id], (b) => setAns((a) => ({ ...a, [q.id]: b })))}
          </li>
        ))}
      </ol>
      {done && (
        <div className={`rounded-xl p-4 ${score === QUESTIONS.length ? 'bg-green-50 border border-green-200' : 'bg-amber-50 border border-amber-200'}`} role="status">
          <p className="font-semibold text-surface-900">
            {t(`جاهزيتك: ${score} من ${QUESTIONS.length}`, `Your readiness: ${score} of ${QUESTIONS.length}`)}
          </p>
          <p className="text-sm text-surface-700 mt-1">
            {big
              ? t('للشركات بإيرادات 50 مليون درهم أو أكثر: كان تعيين المزود مطلوباً بحلول 30 أكتوبر 2026، والبدء في 1 يناير 2027.',
                'With revenue of AED 50M or more, the provider was due by 30 October 2026 and e-invoicing started on 1 January 2027.')
              : t('عيّن مزوداً معتمداً بحلول 31 مارس 2027. يبدأ إصدار الفواتير الإلكترونية في 1 يوليو 2027.',
                'Appoint an accredited provider by 31 March 2027. E-invoicing starts on 1 July 2027.')}
          </p>
          {score < QUESTIONS.length && (
            <ul className="list-disc ps-5 mt-2 space-y-1 text-sm text-surface-800">
              {QUESTIONS.filter((q) => !ans[q.id]).map((q) => <li key={q.id}>{t(q.fixAr, q.fixEn)}</li>)}
            </ul>
          )}
        </div>
      )}
    </section>
  )
}

// ─── Invoice checker ────────────────────────────────────────────────────────

function PartyFields({ who, p, set, buyer }: { who: string; p: EInvoiceCheckParty; set: (p: EInvoiceCheckParty) => void; buyer?: boolean }) {
  const { t } = useLang()
  const f = (k: keyof EInvoiceCheckParty) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => set({ ...p, [k]: e.target.value })
  const id = (k: string) => `${who}-${k}`
  return (
    <div className="grid grid-cols-2 gap-3">
      <div className="col-span-2">
        <label htmlFor={id('name')} className={label}>{t('الاسم القانوني', 'Legal name')}</label>
        <input id={id('name')} className={input} value={p.name} onChange={f('name')} maxLength={200} />
      </div>
      <div>
        <label htmlFor={id('tin')} className={label}>{t('رقم التعريف الضريبي (10 أرقام)', 'TIN (10 digits)')}</label>
        <input id={id('tin')} dir="ltr" inputMode="numeric" className={input} value={p.tin} onChange={f('tin')} maxLength={10} />
      </div>
      <div>
        <label htmlFor={id('trn')} className={label}>{t('رقم التسجيل الضريبي (15 رقماً)', 'TRN (15 digits)')}</label>
        <input id={id('trn')} dir="ltr" inputMode="numeric" className={input} value={p.trn} onChange={f('trn')} maxLength={15}
          placeholder={buyer ? t('إن وُجد', 'if registered') : t('اتركه فارغاً إن لم تكن مسجلاً', 'empty if not VAT-registered')} />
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
        <div className="col-span-2">
          <label htmlFor={id('auth')} className={label}>
            {p.legal_id_type === 'TL' ? t('جهة إصدار الرخصة', 'Licensing authority') : t('بلد الجواز', 'Passport country')}
          </label>
          <input id={id('auth')} className={input} value={p.legal_authority} onChange={f('legal_authority')} maxLength={200} />
        </div>
      )}
      <div className="col-span-2">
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

function Checker() {
  const { t } = useLang()
  const [kind, setKind] = useState<'invoice' | 'credit_note'>('invoice')
  const [seller, setSeller] = useState<EInvoiceCheckParty>(emptyParty)
  const [buyer, setBuyer] = useState<EInvoiceCheckParty>(emptyParty)
  const [buyerKind, setBuyerKind] = useState<BuyerKind>('business')
  const [lines, setLines] = useState<Line[]>([{ description: '', quantity: '1', unit_price: '', vat_category: 'standard' }])
  const [issueDate, setIssueDate] = useState(today)
  const [dueDate, setDueDate] = useState('')
  const [iban, setIban] = useState('')
  const [exemption, setExemption] = useState('')
  const [preceding, setPreceding] = useState('')
  const [reason, setReason] = useState('DL8.61.1.A')
  const [result, setResult] = useState<EInvoiceCheckResult | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  const hasExempt = lines.some((l) => l.vat_category === 'exempt')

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
    } catch (err) {
      setResult(null)
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }

  const downloadXML = () => {
    if (!result?.xml) return
    const url = URL.createObjectURL(new Blob([result.xml], { type: 'application/xml' }))
    const a = document.createElement('a')
    a.href = url
    a.download = 'pint-ae-sample.xml'
    a.click()
    URL.revokeObjectURL(url)
  }

  const setLine = (i: number, k: keyof Line, v: string) => setLines(lines.map((l, j) => (j === i ? { ...l, [k]: v } : l)))
  const aed = (n: number) => n.toLocaleString('en-AE', { minimumFractionDigits: 2, maximumFractionDigits: 2 })

  return (
    <section className="bg-white rounded-2xl border border-surface-200 p-6 space-y-6" id="check">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 className="text-lg font-semibold text-surface-900">{t('٢. افحص فاتورة', '2. Check an invoice')}</h2>
          <p className="text-sm text-surface-500">
            {t('أدخل بيانات فاتورة حقيقية. نطبّق قواعد PINT AE نفسها التي يستخدمها Masaar، ولا نحفظ شيئاً.',
              'Type in a real invoice. We run the same PINT AE rules Masaar uses, and store nothing.')}
          </p>
        </div>
        <button type="button" onClick={example} className="text-sm px-3 py-1.5 rounded-lg border border-surface-200 hover:bg-surface-50">
          {t('املأ بمثال', 'Fill with an example')}
        </button>
      </div>

      <form onSubmit={check} className="space-y-6">
        <div className="flex flex-wrap gap-4 items-end">
          <div>
            <label htmlFor="ei-kind" className={label}>{t('نوع المستند', 'Document')}</label>
            <select id="ei-kind" className={input} value={kind} onChange={(e) => setKind(e.target.value as 'invoice' | 'credit_note')}>
              <option value="invoice">{t('فاتورة', 'Invoice')}</option>
              <option value="credit_note">{t('إشعار دائن', 'Credit note')}</option>
            </select>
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

        <div className="grid md:grid-cols-2 gap-6">
          <fieldset className="space-y-3">
            <legend className="font-medium text-surface-900 mb-2">{t('البائع (شركتك)', 'Seller (your company)')}</legend>
            <PartyFields who="seller" p={seller} set={setSeller} />
            {kind === 'invoice' && (
              <div>
                <label htmlFor="ei-iban" className={label}>IBAN</label>
                <input id="ei-iban" dir="ltr" className={input} value={iban} onChange={(e) => setIban(e.target.value)} maxLength={34} placeholder="AE07 0331 2345 6789 0123 456" />
              </div>
            )}
          </fieldset>
          <fieldset className="space-y-3">
            <legend className="font-medium text-surface-900 mb-2">{t('المشتري', 'Buyer')}</legend>
            <div className="flex flex-wrap gap-2" role="radiogroup" aria-label={t('نوع المشتري', 'Buyer type')}>
              {([
                ['business', 'شركة مسجلة في الفوترة الإلكترونية', 'Business on e-invoicing'],
                ['not_yet', 'شركة غير مسجلة بعد', 'Business not on it yet'],
                ['individual', 'فرد', 'Individual'],
              ] as [BuyerKind, string, string][]).map(([v, ar, en]) => (
                <button key={v} type="button" role="radio" aria-checked={buyerKind === v} onClick={() => setBuyerKind(v)}
                  className={`text-xs px-3 py-1.5 rounded-full border ${buyerKind === v ? 'bg-primary-600 text-white border-primary-600' : 'bg-white border-surface-200 text-surface-700'}`}>
                  {t(ar, en)}
                </button>
              ))}
            </div>
            {buyerKind === 'individual'
              ? <p className="text-sm text-surface-600">{t('المبيعات للأفراد خارج نطاق الفوترة الإلكترونية.', 'Sales to individuals are outside e-invoicing.')}</p>
              : <PartyFields who="buyer" p={buyer} set={setBuyer} buyer />}
          </fieldset>
        </div>

        <fieldset className="space-y-3">
          <legend className="font-medium text-surface-900 mb-2">{t('البنود', 'Lines')}</legend>
          {lines.map((l, i) => (
            <div key={i} className="grid grid-cols-12 gap-2 items-end">
              <div className="col-span-12 sm:col-span-5">
                <label htmlFor={`ln-d-${i}`} className={label}>{t('الوصف', 'Description')}</label>
                <input id={`ln-d-${i}`} className={input} value={l.description} onChange={(e) => setLine(i, 'description', e.target.value)} maxLength={500} />
              </div>
              <div className="col-span-3 sm:col-span-1">
                <label htmlFor={`ln-q-${i}`} className={label}>{t('الكمية', 'Qty')}</label>
                <input id={`ln-q-${i}`} type="number" min="0" step="any" className={input} value={l.quantity} onChange={(e) => setLine(i, 'quantity', e.target.value)} />
              </div>
              <div className="col-span-4 sm:col-span-2">
                <label htmlFor={`ln-p-${i}`} className={label}>{t('السعر (درهم)', 'Price (AED)')}</label>
                <input id={`ln-p-${i}`} type="number" min="0" step="any" className={input} value={l.unit_price} onChange={(e) => setLine(i, 'unit_price', e.target.value)} />
              </div>
              <div className="col-span-4 sm:col-span-3">
                <label htmlFor={`ln-c-${i}`} className={label}>{t('ضريبة القيمة المضافة', 'VAT')}</label>
                <select id={`ln-c-${i}`} className={input} value={l.vat_category} onChange={(e) => setLine(i, 'vat_category', e.target.value)}>
                  {CATEGORIES.map(([v, ar, en]) => <option key={v} value={v}>{t(ar, en)}</option>)}
                </select>
              </div>
              <div className="col-span-1">
                {lines.length > 1 && (
                  <button type="button" onClick={() => setLines(lines.filter((_, j) => j !== i))} aria-label={t('حذف البند', 'Remove line')}
                    className="w-full py-2 text-surface-400 hover:text-red-600">×</button>
                )}
              </div>
            </div>
          ))}
          {lines.length < 50 && (
            <button type="button" onClick={() => setLines([...lines, { description: '', quantity: '1', unit_price: '', vat_category: 'standard' }])}
              className="text-sm text-primary-600 hover:underline">+ {t('إضافة بند', 'Add line')}</button>
          )}
          {hasExempt && (
            <div className="max-w-sm">
              <label htmlFor="ei-vatex" className={label}>{t('رمز سبب الإعفاء (من مزودك)', 'Exemption reason code (from your provider)')}</label>
              <input id="ei-vatex" dir="ltr" className={input} value={exemption} onChange={(e) => setExemption(e.target.value)} maxLength={200} />
            </div>
          )}
          {kind === 'credit_note' && (
            <div className="grid sm:grid-cols-2 gap-3 max-w-xl">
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
        </fieldset>

        <button type="submit" disabled={busy}
          className="px-5 py-2.5 rounded-xl bg-primary-600 text-white font-medium hover:bg-primary-700 disabled:opacity-60">
          {busy ? t('جارٍ الفحص…', 'Checking…') : t('افحص الفاتورة', 'Check invoice')}
        </button>
        {error && <p className="text-sm text-red-600" role="alert">{error}</p>}
      </form>

      {result && (
        <div className="rounded-xl border border-surface-200 p-5 space-y-4" role="status" aria-live="polite">
          {!result.in_scope ? (
            <p className="font-semibold text-surface-900">{t('لا حاجة لفاتورة إلكترونية: أصدر فاتورتك الضريبية المعتادة.', 'No e-invoice needed: issue your normal tax invoice.')}</p>
          ) : (
            <>
              <div className="flex flex-wrap items-center gap-3">
                <span className={`px-3 py-1 rounded-full text-sm font-semibold ${result.ready ? 'bg-green-100 text-green-800' : 'bg-amber-100 text-amber-800'}`}>
                  {result.ready ? t('✓ جاهزة للفوترة الإلكترونية', '✓ Ready for e-invoicing') : t(`${result.missing.length} نقاط ناقصة`, `${result.missing.length} things missing`)}
                </span>
                <span className="text-sm text-surface-700">
                  {result.document_name} ({result.document_type})
                </span>
                <span className="text-sm text-surface-700">
                  {t('أصدرها قبل', 'Issue by')} <strong dir="ltr">{result.issue_by}</strong>
                </span>
              </div>
              <p className="text-sm text-surface-700" dir="ltr">
                {t('المجموع', 'Net')} AED {aed(result.net)} · VAT AED {aed(result.vat)} · {t('الإجمالي', 'Total')} AED {aed(result.total)}
              </p>
              {result.missing.length > 0 && (
                <div>
                  <p className="text-sm font-medium text-surface-900">{t('ما ينقص فاتورتك:', 'What your invoice lacks:')}</p>
                  <ul className="list-disc ps-5 mt-1 space-y-1 text-sm text-surface-800" dir="ltr">
                    {result.missing.map((m) => <li key={m}>{m}</li>)}
                  </ul>
                </div>
              )}
              {result.xml && (
                <button type="button" onClick={downloadXML} className="text-sm px-3 py-1.5 rounded-lg border border-surface-200 hover:bg-surface-50">
                  {t('تنزيل ملف PINT AE التجريبي', 'Download the sample PINT AE file')}
                </button>
              )}
            </>
          )}
          {result.notes.length > 0 && (
            <ul className="text-xs text-surface-500 space-y-1" dir="ltr">
              {result.notes.map((n) => <li key={n}>{n}</li>)}
            </ul>
          )}
          <div className="rounded-lg bg-primary-50 p-4 text-sm text-surface-800">
            {t('Masaar يُنشئ هذا الملف تلقائياً من كل فاتورة تصدرها، ويحسب نوع المستند والموعد النهائي لك.',
              'Masaar builds this file automatically from every invoice you issue, and works out the document type and deadline for you.')}
            {' '}
            <a href="#start" className="font-medium text-primary-700 hover:underline">{t('ابدأ الآن', 'Get started')}</a>
          </div>
        </div>
      )}
    </section>
  )
}

// ─── Page ───────────────────────────────────────────────────────────────────

export function EInvoiceChecker() {
  const { lang, setLang, t } = useLang()
  // The countdown renders after mount so the server and browser agree on the HTML.
  const [now, setNow] = useState<number | null>(null)
  useEffect(() => setNow(Date.now()), [])
  const appoint = useMemo(() => (now === null ? null : daysUntil(APPOINT_BY, now)), [now])
  const live = useMemo(() => (now === null ? null : daysUntil(GO_LIVE, now)), [now])

  return (
    <div className="min-h-screen bg-surface-50">
      <header className="h-16 flex items-center justify-between px-6 bg-white border-b border-surface-200 sticky top-0 z-30">
        <Link href="/" className="flex items-center gap-2" aria-label="Masaar">
          <span className="w-8 h-8 rounded-lg bg-primary-600 text-white font-bold flex items-center justify-center">M</span>
          <span className="font-semibold text-surface-900">Masaar</span>
        </Link>
        <div className="flex items-center gap-2">
          <Link href="/help/e-invoicing" className="text-sm text-surface-600 hover:text-surface-900 px-2">{t('الدليل', 'Guide')}</Link>
          <button type="button" onClick={() => setLang(lang === 'ar' ? 'en' : 'ar')}
            className="text-xs font-medium px-2.5 py-1.5 rounded-lg border border-surface-200 text-surface-600 hover:bg-surface-50">
            {lang === 'ar' ? 'EN' : 'عربي'}
          </button>
          <Link href="/login" className="text-sm font-medium px-3 py-1.5 rounded-lg bg-primary-600 text-white hover:bg-primary-700">
            {t('تسجيل الدخول', 'Sign in')}
          </Link>
        </div>
      </header>

      <main className="max-w-5xl mx-auto px-6 py-10 space-y-8">
        <section className="text-center space-y-4">
          <p className="text-xs font-semibold uppercase tracking-wider text-primary-700">{t('مجاني · بدون تسجيل', 'Free · no sign-up')}</p>
          <h1 className="text-3xl sm:text-4xl font-bold text-surface-900">
            {t('هل فواتيرك جاهزة للفوترة الإلكترونية في الإمارات؟', 'Are your invoices ready for UAE e-invoicing?')}
          </h1>
          <p className="text-surface-600 max-w-2xl mx-auto">
            {t('من 1 يوليو 2027، يجب على معظم الشركات في الإمارات إرسال فواتيرها إلكترونياً عبر مزود خدمة معتمد. افحص جاهزيتك في دقيقتين.',
              'From 1 July 2027, most UAE businesses must send their invoices electronically through an accredited provider. Check where you stand in two minutes.')}
          </p>
          <div className="grid sm:grid-cols-2 gap-4 max-w-2xl mx-auto pt-2">
            <div className="bg-white rounded-2xl border border-surface-200 p-5">
              <p className="text-4xl font-bold text-surface-900" dir="ltr">{appoint ?? '—'}</p>
              <p className="text-sm text-surface-600">{t('يوماً لتعيين مزود الخدمة (31 مارس 2027)', 'days to appoint your provider (31 March 2027)')}</p>
            </div>
            <div className="bg-white rounded-2xl border border-surface-200 p-5">
              <p className="text-4xl font-bold text-surface-900" dir="ltr">{live ?? '—'}</p>
              <p className="text-sm text-surface-600">{t('يوماً حتى بدء الفوترة الإلكترونية (1 يوليو 2027)', 'days until e-invoicing starts (1 July 2027)')}</p>
            </div>
          </div>
          <p className="text-xs text-surface-500">
            {t('للشركات بإيرادات أقل من 50 مليون درهم. الغرامات: 5,000 درهم شهرياً دون مزود، و100 درهم عن كل فاتورة إلكترونية لم تُصدر.',
              'For businesses with revenue under AED 50M. Penalties: AED 5,000 a month without a provider, and AED 100 for each e-invoice not issued.')}
          </p>
          <a href="#check" className="inline-block px-5 py-2.5 rounded-xl bg-primary-600 text-white font-medium hover:bg-primary-700">
            {t('افحص فاتورة الآن', 'Check an invoice now')}
          </a>
        </section>

        <Quiz />
        <Checker />

        <section id="start" className="bg-surface-900 text-white rounded-2xl p-8 space-y-3">
          <h2 className="text-xl font-semibold">{t('جاهز قبل الموعد مع Masaar', 'Be ready before the deadline with Masaar')}</h2>
          <ul className="list-disc ps-5 space-y-1 text-sm text-surface-200">
            <li>{t('فواتير ضريبية للإمارات، وملف PINT AE لكل فاتورة تلقائياً', 'UAE tax invoices, with the PINT AE file built for each one automatically')}</li>
            <li>{t('نوع المستند الصحيح والموعد النهائي لكل فاتورة', 'The right document type and the deadline for every invoice')}</li>
            <li>{t('إدارة العملاء والعقارات والإيجارات وواتساب في مكان واحد', 'Your leads, properties, rentals and WhatsApp in one place')}</li>
            <li>{t('مفتوح المصدر: بياناتك ملكك', 'Open source: your data stays yours')}</li>
          </ul>
          <div className="flex flex-wrap gap-3 pt-2">
            {SIGNUP_ENABLED && (
              <Link href="/signup" className="px-4 py-2 rounded-lg bg-white text-surface-900 font-medium hover:bg-surface-100">{t('ابدأ مجاناً', 'Start free')}</Link>
            )}
            <a href={BOOK_A_CALL} target="_blank" rel="noopener noreferrer"
              className={`px-4 py-2 rounded-lg font-medium ${SIGNUP_ENABLED ? 'border border-white/40 hover:bg-white/10' : 'bg-white text-surface-900 hover:bg-surface-100'}`}>
              {t('احجز مكالمة', 'Book a call')}
            </a>
            <Link href="/help/e-invoicing" className="px-4 py-2 rounded-lg border border-white/40 hover:bg-white/10">{t('اقرأ الدليل', 'Read the guide')}</Link>
          </div>
        </section>

        <section className="space-y-4">
          <h2 className="text-lg font-semibold text-surface-900">{t('أسئلة شائعة', 'Questions')}</h2>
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
            <details key={qe} className="bg-white rounded-xl border border-surface-200 p-4">
              <summary className="font-medium text-surface-900 cursor-pointer">{t(qa, qe)}</summary>
              <p className="text-sm text-surface-600 mt-2">{t(aa, ae)}</p>
            </details>
          ))}
          <p className="text-xs text-surface-400">
            {t('هذه الأداة تطبق إرشادات وزارة المالية للفوترة الإلكترونية (الإصدار 2.1) ولا تُعد استشارة ضريبية.',
              'This tool follows the Ministry of Finance e-invoicing guidelines (v2.1). It is not tax advice.')}
          </p>
        </section>
      </main>
    </div>
  )
}
