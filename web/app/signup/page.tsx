'use client'

import { useRef, useState } from 'react'
import { useRouter } from 'next/navigation'
import Link from 'next/link'
import { Turnstile } from '@marsidev/react-turnstile'
import type { TurnstileInstance } from '@marsidev/react-turnstile'
import { useAuthStore } from '@/store/auth'
import api from '@/lib/api'
import type { LoginResponse } from '@/types'

const TURNSTILE_SITE_KEY = process.env.NEXT_PUBLIC_TURNSTILE_SITE_KEY ?? ''
const SIGNUP_ENABLED = process.env.NEXT_PUBLIC_SIGNUP_ENABLED !== 'false'
const PROVIDER_NAME = process.env.NEXT_PUBLIC_ACCOUNT_PROVIDER_NAME ?? ''
const PROVIDER_URL = process.env.NEXT_PUBLIC_ACCOUNT_PROVIDER_URL ?? ''
const TERMS_URL = process.env.NEXT_PUBLIC_TERMS_URL || '/terms'
const PRIVACY_URL = process.env.NEXT_PUBLIC_PRIVACY_URL || '/privacy'

// workspaceId makes the company's internal identifier (the API's subdomain field) from its name,
// with a random suffix so two companies with the same name never collide. People never see it.
function workspaceId(company: string): string {
  const slug = company.toLowerCase().normalize('NFKD').replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 30)
  const rand = Math.random().toString(36).slice(2, 7).padEnd(5, '0')
  return `${slug.length >= 2 ? slug : 'co'}-${rand}`
}

export default function SignupPage() {
  const { setSession } = useAuthStore()
  const router = useRouter()
  const turnstileRef = useRef<TurnstileInstance>(null)

  const [name, setName] = useState('')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [companyName, setCompanyName] = useState('')
  const [acceptTerms, setAcceptTerms] = useState(false)
  const [sentTo, setSentTo] = useState('')
  const [resent, setResent] = useState(false)
  const [turnstileToken, setTurnstileToken] = useState<string | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setError('')

    if (!name || !email || !password || !companyName) {
      setError('All fields are required')
      return
    }
    if (!acceptTerms) {
      setError('Please accept the terms of service and privacy policy')
      return
    }

    // A Turnstile token can be redeemed with Cloudflare only once. The API verifies it itself
    // (when it has a secret key), so it is only required here and must NOT be pre-verified
    // through /api/verify-turnstile: that spent the token and made the API's check fail with
    // "timeout-or-duplicate", so signup never succeeded when captcha was enabled on both sides.
    if (TURNSTILE_SITE_KEY && !turnstileToken) {
      setError('Please complete the security check')
      return
    }

    setLoading(true)
    try {
      const res = await api.auth.register({
        name,
        email,
        password,
        company_name: companyName,
        subdomain: workspaceId(companyName),
        turnstile_token: turnstileToken ?? '',
        accept_terms: acceptTerms,
      })
      if ('verification_required' in res) {
        // No session yet: the link in the email signs the user in.
        setSentTo(res.email)
        return
      }
      const session = res as LoginResponse
      setSession(session.access_token, session.user, session.company)
      router.push('/onboarding')
    } catch (err: any) {
      // The API answers conflicts with machine codes; show people a sentence instead.
      const messages: Record<string, string> = {
        email_taken: 'An account with this email already exists. Sign in instead.',
        subdomain_taken: 'Something went wrong creating your workspace. Please try again.',
      }
      setError(messages[err.message] || err.message || 'Registration failed')
      turnstileRef.current?.reset()
      setTurnstileToken(null)
    } finally {
      setLoading(false)
    }
  }


  if (!SIGNUP_ENABLED) {
    return (
      <div className="min-h-screen bg-gradient-to-br from-blue-50 via-white to-blue-50 flex items-center justify-center p-4">
        <div className="w-full max-w-md text-center bg-white rounded-2xl shadow-xl border border-gray-100 p-8 space-y-4">
          <h1 className="text-2xl font-bold text-gray-900">Masaar CRM</h1>
          <p className="text-gray-600 text-sm" dir="ltr">
            {PROVIDER_NAME
              ? `Masaar CRM is included with ${PROVIDER_NAME} plans, and your account is created there. Open it from your ${PROVIDER_NAME} dashboard.`
              : 'Sign-up is closed on this instance. Accounts are created for you by your provider.'}
          </p>
          <p className="text-gray-600 text-sm" dir="rtl">
            {PROVIDER_NAME
              ? `مسار CRM متاح مع اشتراكات ${PROVIDER_NAME}، ويتم إنشاء حسابك هناك. افتحه من لوحة ${PROVIDER_NAME}.`
              : 'التسجيل مغلق في هذه النسخة. يتم إنشاء الحسابات من قبل مزود الخدمة.'}
          </p>
          <div className="flex justify-center gap-4 text-sm font-medium">
            {PROVIDER_NAME && PROVIDER_URL && (
              <a href={PROVIDER_URL} className="text-blue-600 hover:text-blue-700">{`Go to ${PROVIDER_NAME}`}</a>
            )}
            <Link href="/login" className="text-blue-600 hover:text-blue-700">Sign in · تسجيل الدخول</Link>
          </div>
        </div>
      </div>
    )
  }

  if (sentTo) {
    const resend = async () => {
      try {
        await api.auth.resendVerification(sentTo)
      } finally {
        setResent(true)
      }
    }
    return (
      <div className="min-h-screen bg-gradient-to-br from-blue-50 via-white to-blue-50 flex items-center justify-center p-4">
        <div className="w-full max-w-md text-center bg-white rounded-2xl shadow-xl border border-gray-100 p-8 space-y-4">
          <div className="mx-auto w-12 h-12 rounded-full bg-blue-50 text-blue-600 flex items-center justify-center">
            <svg className="w-6 h-6" fill="none" viewBox="0 0 24 24" stroke="currentColor" strokeWidth={2} aria-hidden="true">
              <path strokeLinecap="round" strokeLinejoin="round" d="M3 8l9 6 9-6M5 19h14a2 2 0 002-2V7a2 2 0 00-2-2H5a2 2 0 00-2 2v10a2 2 0 002 2z" />
            </svg>
          </div>
          <h1 className="text-xl font-bold text-gray-900" dir="ltr">Check your inbox</h1>
          <p className="text-sm text-gray-600" dir="ltr">
            We sent a link to <span className="font-medium text-gray-900">{sentTo}</span>. Open it to confirm your email and start using Masaar. The link works for 24 hours.
          </p>
          <p className="text-sm text-gray-600" dir="rtl">
            أرسلنا رابطاً إلى بريدك الإلكتروني. افتحه لتأكيد بريدك والبدء في استخدام مسار.
          </p>
          <p className="text-xs text-gray-500" dir="ltr">No email? Check your spam folder, or ask for a new link.</p>
          <button
            type="button"
            onClick={resend}
            disabled={resent}
            className="text-sm font-medium text-blue-600 hover:text-blue-700 disabled:text-gray-400"
          >
            {resent ? 'A new link is on its way' : 'Send a new link'}
          </button>
        </div>
      </div>
    )
  }

  return (
    <div className="min-h-screen bg-gradient-to-br from-blue-50 via-white to-blue-50 flex items-center justify-center p-4">
      <div className="w-full max-w-md">
        <div className="text-center mb-8">
          <h1 className="text-3xl font-bold text-gray-900">Masaar CRM</h1>
          <p className="text-gray-500 mt-1">{'Create your account'}</p>
        </div>

        <form onSubmit={handleSubmit} className="bg-white rounded-2xl shadow-xl border border-gray-100 p-8 space-y-5">
          {error && (
            <div className="bg-red-50 border border-red-200 text-red-700 text-sm rounded-lg px-4 py-3">
              {error}
            </div>
          )}

          <div>
            <label className="block text-sm font-medium text-gray-700 mb-1">{'Company Name'}</label>
            <input
              type="text"
              value={companyName}
              onChange={e => setCompanyName(e.target.value)}
              className="w-full rounded-lg border border-gray-300 px-4 py-2.5 text-sm focus:ring-2 focus:ring-blue-500 focus:border-transparent outline-none"
              placeholder="e.g. Dubai Properties LLC"
              required
            />
          </div>

          <div>
            <label className="block text-sm font-medium text-gray-700 mb-1">{'Full Name'}</label>
            <input
              type="text"
              value={name}
              onChange={e => setName(e.target.value)}
              className="w-full rounded-lg border border-gray-300 px-4 py-2.5 text-sm focus:ring-2 focus:ring-blue-500 focus:border-transparent outline-none"
              placeholder="Ahmed Al Maktoum"
              required
            />
          </div>

          <div>
            <label className="block text-sm font-medium text-gray-700 mb-1">{'Email'}</label>
            <input
              type="email"
              value={email}
              onChange={e => setEmail(e.target.value)}
              className="w-full rounded-lg border border-gray-300 px-4 py-2.5 text-sm focus:ring-2 focus:ring-blue-500 focus:border-transparent outline-none"
              placeholder="ahmed@example.com"
              required
            />
          </div>

          <div>
            <label className="block text-sm font-medium text-gray-700 mb-1">{'Password'}</label>
            <input
              type="password"
              value={password}
              onChange={e => setPassword(e.target.value)}
              className="w-full rounded-lg border border-gray-300 px-4 py-2.5 text-sm focus:ring-2 focus:ring-blue-500 focus:border-transparent outline-none"
              placeholder="Min. 8 characters, 1 uppercase, 1 number"
              minLength={8}
              required
            />
            {password && password.length < 8 && (
              <p className="text-xs text-red-500 mt-1">Password must be at least 8 characters</p>
            )}
          </div>

          <label className="flex items-start gap-2 text-sm text-gray-600">
            <input
              type="checkbox"
              checked={acceptTerms}
              onChange={e => setAcceptTerms(e.target.checked)}
              className="mt-0.5 h-4 w-4 rounded border-gray-300 text-blue-600 focus:ring-blue-500"
              required
            />
            <span>
              I agree to the{' '}
              <a href={TERMS_URL} target="_blank" rel="noopener noreferrer" className="text-blue-600 hover:underline">Terms of Service</a>
              {' '}and{' '}
              <a href={PRIVACY_URL} target="_blank" rel="noopener noreferrer" className="text-blue-600 hover:underline">Privacy Policy</a>.
            </span>
          </label>

          {TURNSTILE_SITE_KEY && (
            <div className="flex justify-center">
              <Turnstile
                ref={turnstileRef}
                siteKey={TURNSTILE_SITE_KEY}
                onSuccess={setTurnstileToken}
                onExpire={() => setTurnstileToken(null)}
                onError={() => setTurnstileToken(null)}
              />
            </div>
          )}

          <button
            type="submit"
            disabled={loading || !acceptTerms || (!!TURNSTILE_SITE_KEY && !turnstileToken)}
            className="w-full bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white font-medium rounded-lg py-2.5 text-sm transition"
          >
            {loading ? 'Creating account…' : 'Create account'}
          </button>

          <p className="text-center text-sm text-gray-500">
            {'Already have an account?'}{' '}
            <Link href="/login" className="text-blue-600 hover:underline font-medium">
              {'Sign in'}
            </Link>
          </p>
        </form>
      </div>
    </div>
  )
}
