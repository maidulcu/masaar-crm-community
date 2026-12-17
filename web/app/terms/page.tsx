import type { Metadata } from 'next'
import { Contact, LegalPage, OPERATOR, Section } from '@/components/legal/LegalPage'

export const metadata: Metadata = {
  title: 'Terms of Service | Masaar',
  description: 'The terms for using the hosted Masaar CRM service.',
}

export default function TermsPage() {
  return (
    <LegalPage
      title="Terms of Service"
      arabicNote="هذه شروط استخدام خدمة مسار CRM المستضافة. النسخة الإنجليزية هي المعتمدة."
    >
      <Section title="1. Who we are and what these terms cover">
        <p>
          Masaar CRM is a customer relationship management service for real-estate businesses. The hosted
          service at this address is run by {OPERATOR} (&quot;we&quot;, &quot;us&quot;). These terms apply when you
          create an account or use the hosted service. By creating an account you accept them on behalf of
          yourself and the company you register.
        </p>
        <p>
          Masaar is also open-source software you can run on your own servers. These terms do not cover a
          copy you run yourself; the software licence does.
        </p>
      </Section>

      <Section title="2. Your account">
        <p>
          You must give accurate details, keep your password and sign-in links private, and be authorised to
          act for the company you register. The person who signs up is the company&apos;s first administrator
          and decides who else gets access. You are responsible for what happens under your company&apos;s
          accounts.
        </p>
        <p>You must confirm your email address before you can use the service.</p>
      </Section>

      <Section title="3. Your data">
        <p>
          The leads, contacts, listings, invoices, messages and files you put into Masaar belong to you. We
          process them only to run the service for you, as described in our Privacy Policy. You are
          responsible for having a lawful basis to store and contact the people whose details you add, and
          for following the rules that apply to your business, including UAE data protection law, RERA and
          tax rules, and the terms of any messaging channel you connect.
        </p>
        <p>
          You can export your data while your account is active. If you ask us to close your account, we
          delete your company&apos;s data after a short grace period, except where the law requires us to keep it.
        </p>
      </Section>

      <Section title="4. Acceptable use">
        <p>You must not use the service to:</p>
        <ul className="list-disc space-y-1 pl-5">
          <li>send spam or messages people have not agreed to receive;</li>
          <li>store or share unlawful, fraudulent or misleading content, including fake listings;</li>
          <li>break into, overload or probe the service or other customers&apos; data;</li>
          <li>resell the hosted service, or use it to build a competing service, without our written agreement.</li>
        </ul>
        <p>We may suspend an account that breaks these rules or puts the service or other customers at risk.</p>
      </Section>

      <Section title="5. Plans, limits and changes">
        <p>
          The free plan has limits, such as the number of users and records, shown in the app. Some features
          need a paid plan. We may change plans, limits and features; we will give reasonable notice before a
          change takes away something you rely on. Paid plans, when offered, are billed as stated at purchase.
        </p>
        <p>
          We may close free accounts that have not been used for a long time. We will email the administrator
          first and give time to export the data.
        </p>
      </Section>

      <Section title="6. Third-party services">
        <p>
          Some features connect to services run by others, such as WhatsApp, email providers, property portals
          and e-invoicing service providers. Your use of those services is governed by their own terms, and we
          are not responsible for them. Masaar helps you prepare e-invoices but does not give tax advice;
          check your obligations with your adviser or the Federal Tax Authority.
        </p>
      </Section>

      <Section title="7. Availability and liability">
        <p>
          We work to keep the service available and your data safe, but the service is provided &quot;as is&quot;,
          without a guaranteed uptime unless a written agreement says otherwise. Keep your own copies of data
          you cannot afford to lose.
        </p>
        <p>
          To the extent the law allows, we are not liable for indirect or consequential loss, lost profits or
          lost business, and our total liability for any claim is limited to the amount you paid us in the 12
          months before it, or AED 500 if you use only the free plan.
        </p>
      </Section>

      <Section title="8. Ending the service">
        <p>
          You can stop using the service at any time. We may end it for your company with 30 days&apos; notice,
          or straight away for a serious breach of these terms. After the account ends, sections 3, 7 and 9
          continue to apply.
        </p>
      </Section>

      <Section title="9. Law and changes to these terms">
        <p>
          These terms are governed by the laws of the United Arab Emirates as applied in the Emirate of Dubai,
          and its courts decide any dispute. We may update these terms; for important changes we will notify
          administrators by email or in the app before they take effect.
        </p>
        <p>Questions about these terms: <Contact />.</p>
      </Section>
    </LegalPage>
  )
}
