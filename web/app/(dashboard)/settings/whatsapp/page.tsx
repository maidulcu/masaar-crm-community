'use client'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useRouter } from 'next/navigation'
import { Header } from '@/components/layout/Header'
import { api, type ConnectWhatsAppRequest, type WAAccount, type WhatsAppSettings } from '@/lib/api'
import { useAuthStore } from '@/store/auth'
import { useLang } from '@/context/LangContext'

// Meta's JavaScript SDK, loaded only on this page.
type FBLoginResponse = { authResponse?: { code?: string } | null }
type FBSDK = {
  init: (o: { appId: string; autoLogAppEvents: boolean; xfbml: boolean; version: string }) => void
  login: (cb: (r: FBLoginResponse) => void, o: Record<string, unknown>) => void
}
declare global {
  interface Window { FB?: FBSDK; fbAsyncInit?: () => void }
}

type Session = Omit<ConnectWhatsAppRequest, 'code'>

function isFacebookOrigin(origin: string) {
  try {
    const host = new URL(origin).hostname
    return host === 'facebook.com' || host.endsWith('.facebook.com')
  } catch {
    return false
  }
}

const STATUS: Record<WAAccount['status'], [string, string, string]> = {
  connected: ['متصل', 'Connected', 'bg-green-50 text-green-700'],
  degraded: ['يعمل مع مشاكل', 'Degraded', 'bg-amber-50 text-amber-700'],
  pending: ['قيد الانتظار', 'Pending', 'bg-gray-100 text-gray-700'],
  linking: ['جارٍ الربط', 'Linking', 'bg-gray-100 text-gray-700'],
  logged_out: ['غير متصل', 'Disconnected', 'bg-gray-100 text-gray-600'],
  banned: ['محظور', 'Banned', 'bg-red-50 text-red-700'],
}

export default function WhatsAppSettingsPage() {
  const { user } = useAuthStore()
  const { t } = useLang()
  const router = useRouter()
  const [s, setS] = useState<WhatsAppSettings | null>(null)
  const [sdkReady, setSdkReady] = useState(false)
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState('')
  const [error, setError] = useState('')
  // FB.login's code and the signup session event arrive separately, in either order.
  const code = useRef<string | null>(null)
  const session = useRef<Session | null>(null)

  const load = useCallback(() => {
    api.broadcasts.whatsappSettings().then(setS).catch((e: unknown) => setError(e instanceof Error ? e.message : 'Failed'))
  }, [])

  useEffect(() => {
    if (user && user.role !== 'admin') { router.push('/dashboard'); return }
    load()
  }, [user, router, load])

  // Only this page's own response allows Meta's SDK and popup (see next.config.mjs). After an
  // in-app navigation the document still has the previous page's headers, so load it fully.
  useEffect(() => {
    const nav = performance.getEntriesByType('navigation')[0] as PerformanceNavigationTiming | undefined
    if (nav && new URL(nav.name).pathname !== window.location.pathname) window.location.reload()
  }, [])

  const finish = useCallback(async () => {
    if (!code.current || !session.current) return
    const req: ConnectWhatsAppRequest = { code: code.current, ...session.current }
    code.current = null
    session.current = null
    try {
      const a = await api.broadcasts.connectWhatsApp(req)
      setMsg(t(`تم ربط ${a.phone_e164 ?? 'الرقم'}`, `Connected ${a.phone_e164 ?? 'your number'}`))
      load()
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Failed')
    } finally {
      setBusy(false)
    }
  }, [load, t])

  // Load the SDK and listen for the signup session event once signup is available.
  const signup = s?.embedded_signup
  useEffect(() => {
    if (!signup?.enabled || !signup.app_id) return
    const onMessage = (event: MessageEvent) => {
      if (!isFacebookOrigin(event.origin) || typeof event.data !== 'string') return
      let data: { type?: string; event?: string; data?: Record<string, string> }
      try { data = JSON.parse(event.data) } catch { return }
      if (data.type !== 'WA_EMBEDDED_SIGNUP') return
      const d = data.data ?? {}
      if (data.event === 'FINISH') {
        session.current = { waba_id: d.waba_id, phone_number_id: d.phone_number_id, business_id: d.business_id }
      } else if (data.event === 'FINISH_WHATSAPP_BUSINESS_APP_ONBOARDING') {
        session.current = { waba_id: d.waba_id, business_id: d.business_id, coexistence: true }
      } else if (data.event === 'CANCEL') {
        setBusy(false)
        setError(t('تم إلغاء الربط قبل اكتماله.', 'Sign-up was closed before it finished.'))
        return
      } else if (data.event === 'ERROR') {
        setBusy(false)
        setError(d.error_message || t('أبلغت Meta عن خطأ.', 'Meta reported an error.'))
        return
      }
      void finish()
    }
    window.addEventListener('message', onMessage)

    window.fbAsyncInit = () => {
      window.FB?.init({ appId: signup.app_id!, autoLogAppEvents: true, xfbml: true, version: signup.api_version || 'v21.0' })
      setSdkReady(true)
    }
    if (window.FB) {
      window.fbAsyncInit()
    } else if (!document.getElementById('facebook-jssdk')) {
      const script = document.createElement('script')
      script.id = 'facebook-jssdk'
      script.src = 'https://connect.facebook.net/en_US/sdk.js'
      script.async = true
      script.defer = true
      script.crossOrigin = 'anonymous'
      document.body.appendChild(script)
    }
    return () => window.removeEventListener('message', onMessage)
  }, [signup?.enabled, signup?.app_id, signup?.api_version, finish, t])

  const connect = (coexistence: boolean) => {
    if (!window.FB || !signup?.config_id) return
    setMsg(''); setError(''); setBusy(true)
    code.current = null
    session.current = null
    const extras: Record<string, unknown> = { setup: {} }
    if (coexistence) {
      extras.featureType = 'whatsapp_business_app_onboarding'
      extras.sessionInfoVersion = '3'
    }
    window.FB.login((r) => {
      const c = r.authResponse?.code
      if (!c) { setBusy(false); return }
      code.current = c
      void finish()
    }, { config_id: signup.config_id, response_type: 'code', override_default_response_type: true, extras })
  }

  const disconnect = async (a: WAAccount) => {
    if (!confirm(t(
      `فصل ${a.phone_e164 ?? 'هذا الرقم'}؟ تبقى المحادثات، لكن لن يمكنك الإرسال أو الاستقبال حتى تعيد ربطه.`,
      `Disconnect ${a.phone_e164 ?? 'this number'}? Conversations are kept, but you cannot send or receive until you connect it again.`,
    ))) return
    setMsg(''); setError('')
    try { await api.broadcasts.disconnectWhatsApp(a.id); load() } catch (e) { setError(e instanceof Error ? e.message : 'Failed') }
  }

  if (user?.role !== 'admin' || !s) return null
  const connected = s.accounts.filter((a) => a.own_token)

  return (
    <div className="flex flex-col flex-1 min-h-0">
      <Header title={t('رقم واتساب', 'WhatsApp number')} />
      <main className="flex-1 overflow-y-auto p-6 bg-gray-50">
        <div className="max-w-3xl space-y-4">
          <section className="bg-white rounded-xl border border-gray-200 p-5 space-y-3">
            <h2 className="text-sm font-semibold text-gray-900">{t('ربط رقم شركتك', 'Connect your company’s number')}</h2>
            <p className="text-sm text-gray-600">{t(
              'سجّل الدخول إلى Meta واختر رقم واتساب للأعمال. تصل الرسائل إلى صندوق الوارد، وتدفع شركتك رسوم الرسائل لـ Meta مباشرة دون أي زيادة منا.',
              'Sign in with Meta and pick your WhatsApp Business number. Messages arrive in the inbox, and your company pays Meta directly for messages, with no markup from us.',
            )}</p>
            {signup?.enabled ? (
              <div className="flex flex-wrap gap-2">
                <button type="button" disabled={!sdkReady || busy} onClick={() => connect(false)}
                  className="px-4 py-2 text-sm rounded-lg bg-primary-600 text-white disabled:opacity-50">
                  {busy ? t('جارٍ الربط…', 'Connecting…') : t('ربط رقم جديد', 'Connect a number')}
                </button>
                <button type="button" disabled={!sdkReady || busy} onClick={() => connect(true)}
                  className="px-4 py-2 text-sm rounded-lg border border-gray-300 text-gray-800 disabled:opacity-50">
                  {t('ربط رقم تطبيق واتساب للأعمال', 'Connect my WhatsApp Business app number')}
                </button>
              </div>
            ) : (
              <p className="text-xs text-gray-500 bg-gray-50 p-2 rounded">{t(
                'لم يفعّل هذا الخادم ربط الأرقام الخاصة. يحتاج المسؤول إلى ضبط WA_APP_ID و WA_EMBEDDED_SIGNUP_CONFIG_ID.',
                'This server has not enabled connecting your own number. The server administrator needs to set WA_APP_ID and WA_EMBEDDED_SIGNUP_CONFIG_ID.',
              )}</p>
            )}
            <p className="text-[11px] text-gray-500">{t(
              'رقم تطبيق واتساب للأعمال يبقى يعمل على هاتفك أيضاً. الرقم الجديد يجب ألا يكون مستخدماً في واتساب.',
              'A WhatsApp Business app number keeps working on your phone too. A new number must not already be in use on WhatsApp.',
            )}</p>
            {error && <p role="alert" className="text-xs text-red-600 bg-red-50 p-2 rounded">{error}</p>}
            {msg && <p className="text-xs text-green-700">{msg}</p>}
          </section>

          <section className="bg-white rounded-xl border border-gray-200 p-5 space-y-2">
            <h2 className="text-sm font-semibold text-gray-900">{t('الأرقام', 'Numbers')}</h2>
            {s.accounts.length === 0 && <p className="text-sm text-gray-500">{t('لا توجد أرقام بعد.', 'No numbers yet.')}</p>}
            {s.accounts.map((a) => {
              const [ar, en, cls] = STATUS[a.status] ?? STATUS.pending
              return (
                <div key={a.id} className="flex flex-wrap items-center gap-3 py-2 border-b last:border-0 border-gray-100">
                  <div className="flex-1 min-w-0">
                    <p className="text-sm font-medium text-gray-900" dir="ltr">{a.phone_e164 || a.phone_number_id || t('رقم', 'Number')}</p>
                    <p className="text-xs text-gray-500">
                      {a.display_name}
                      {a.coexistence && ` · ${t('مع تطبيق واتساب للأعمال', 'with the WhatsApp Business app')}`}
                      {!a.own_token && a.status === 'connected' && ` · ${t('رقم الخادم', 'server number')}`}
                    </p>
                    {a.last_error && a.status !== 'connected' && <p className="text-[11px] text-gray-500">{a.last_error}</p>}
                  </div>
                  <span className={`text-xs px-2 py-0.5 rounded ${cls}`}>{t(ar, en)}</span>
                  {a.own_token && (
                    <button type="button" onClick={() => disconnect(a)} className="text-xs text-red-600 hover:underline">{t('فصل', 'Disconnect')}</button>
                  )}
                </div>
              )
            })}
            {connected.length > 0 && <p className="text-[11px] text-gray-500 pt-1">{t(
              'تُرسل الردود من الرقم الذي وصلت عليه المحادثة.',
              'Replies go out from the number the conversation came in on.',
            )}</p>}
          </section>
        </div>
      </main>
    </div>
  )
}
