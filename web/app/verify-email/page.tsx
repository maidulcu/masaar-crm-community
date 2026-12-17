'use client'
import { useState, useEffect, useRef, Suspense } from 'react'
import { useRouter, useSearchParams } from 'next/navigation'
import { api } from '@/lib/api'
import { useAuthStore } from '@/store/auth'
import { useLang } from '@/context/LangContext'
import type { LoginResponse, TwoFactorPending } from '@/types'
import TwoFactorStep from '@/components/auth/TwoFactorStep'

function VerifyEmailContent() {
  const [status, setStatus] = useState<'loading' | 'success' | 'error'>('loading')
  const [error, setError] = useState('')
  const [pending, setPending] = useState<TwoFactorPending | null>(null)
  const router = useRouter()
  const searchParams = useSearchParams()
  const { setSession } = useAuthStore()
  const { setLang, t } = useLang()
  // The token works once: a second run of the effect (React dev mode, a re-render) would spend
  // nothing and report a failure over the success.
  const started = useRef(false)

  useEffect(() => {
    if (started.current) return
    started.current = true
    const token = searchParams.get('token')
    if (!token) {
      setStatus('error')
      setError(t('رابط غير صالح', 'Invalid or missing token'))
      return
    }

    const verifyToken = async () => {
      try {
        const res = await api.auth.verifyEmail(token) as any
        if (res.two_factor_required) {
          setPending(res as TwoFactorPending)
          return
        }
        setSession(res.access_token, res.user, res.company)
        if (res.user.lang_pref) setLang(res.user.lang_pref)
        setStatus('success')
        // A confirmed sign-up goes on to set up the company.
        setTimeout(() => {
          router.push('/onboarding')
        }, 1500)
      } catch (err: any) {
        setStatus('error')
        setError(err.message || t('حدث خطأ', 'Something went wrong'))
      }
    }

    verifyToken()
  }, [searchParams, setSession, setLang, router])

  if (pending) {
    const done = (res: LoginResponse) => {
      setSession(res.access_token, res.user, res.company)
      if (res.user.lang_pref) setLang(res.user.lang_pref)
      router.push('/onboarding')
    }
    return (
      <div className="min-h-screen flex items-center justify-center bg-gray-50 px-4">
        <div className="w-full max-w-sm bg-white rounded-2xl shadow-sm border border-gray-100 p-8">
          <TwoFactorStep pending={pending} onSuccess={done} onCancel={() => router.push('/login')} />
        </div>
      </div>
    )
  }

  return (
    <div className="min-h-screen flex items-center justify-center bg-gray-50 px-4">
      <div className="w-full max-w-sm bg-white rounded-2xl shadow-sm border border-gray-100 p-8 text-center">
        {status === 'loading' && (
          <>
            <div className="animate-spin rounded-full h-12 w-12 border-b-2 border-brand-600 mx-auto mb-4"></div>
            <h3 className="text-lg font-semibold text-gray-900 mb-2">
              {t('جاري تأكيد بريدك...', 'Confirming your email...')}
            </h3>
            <p className="text-sm text-gray-600">
              {t('الرجاء الانتظار', 'Please wait')}
            </p>
          </>
        )}

        {status === 'success' && (
          <>
            <div className="text-green-500 text-4xl mb-4">✓</div>
            <h3 className="text-lg font-semibold text-gray-900 mb-2">
              {t('تم تأكيد بريدك', 'Email confirmed')}
            </h3>
            <p className="text-sm text-gray-600">
              {t('جاري تحويلك...', 'Redirecting you...')}
            </p>
          </>
        )}

        {status === 'error' && (
          <>
            <div className="text-red-500 text-4xl mb-4">✗</div>
            <h3 className="text-lg font-semibold text-gray-900 mb-2">
              {t('تعذّر تأكيد البريد', 'Could not confirm your email')}
            </h3>
            <p className="text-sm text-red-600 mb-2">{error}</p>
            <p className="text-sm text-gray-600 mb-4">
              {t('ربما انتهت صلاحية الرابط أو استُخدم من قبل. سجّل الدخول لطلب رابط جديد.',
                 'The link may have expired or been used already. Sign in to ask for a new one.')}
            </p>
            <button
              onClick={() => router.push('/login')}
              className="text-sm text-brand-600 hover:text-brand-700"
            >
              {t('العودة لتسجيل الدخول', 'Back to sign in')}
            </button>
          </>
        )}
      </div>
    </div>
  )
}

export default function VerifyEmailPage() {
  return (
    <Suspense fallback={
      <div className="min-h-screen flex items-center justify-center bg-gray-50">
        <div className="animate-spin rounded-full h-12 w-12 border-b-2 border-brand-600"></div>
      </div>
    }>
      <VerifyEmailContent />
    </Suspense>
  )
}
