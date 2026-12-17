import type { Metadata } from 'next'
import { Contact, DATA_LOCATION, LegalPage, OPERATOR, Section } from '@/components/legal/LegalPage'

export const metadata: Metadata = {
  title: 'Privacy Policy | Masaar',
  description: 'How the hosted Masaar CRM service handles personal data.',
}

export default function PrivacyPage() {
  return (
    <LegalPage
      title="Privacy Policy"
      arabicNote="توضح هذه السياسة كيف تتعامل خدمة مسار CRM المستضافة مع البيانات الشخصية. النسخة الإنجليزية هي المعتمدة."
    >
      <Section title="1. Who is responsible">
        <p>
          The hosted Masaar CRM service is run by {OPERATOR}. This policy explains what personal data the
          service handles and why. It follows the UAE Personal Data Protection Law (Federal Decree-Law
          No. 45 of 2021).
        </p>
        <p>There are two kinds of data, and our role differs:</p>
        <ul className="list-disc space-y-1 pl-5">
          <li>
            <strong>Account data</strong> about you and your colleagues who use Masaar. We decide how it is
            used, so we are its controller.
          </li>
          <li>
            <strong>Customer data</strong> your company puts into Masaar: leads, contacts, tenants, owners,
            messages, documents. Your company is its controller; we process it only on your instructions, to
            run the service.
          </li>
        </ul>
      </Section>

      <Section title="2. Account data we collect">
        <ul className="list-disc space-y-1 pl-5">
          <li>name, email address, phone number (if you add one), company name and role;</li>
          <li>your password, stored only as a one-way hash;</li>
          <li>sign-in records, IP addresses and an audit log of changes, for security;</li>
          <li>when you accepted these terms and confirmed your email address;</li>
          <li>messages you send us for support.</li>
        </ul>
      </Section>

      <Section title="3. How we use it">
        <p>
          We use account data to create and secure your account, send you sign-in links and service emails,
          enforce plan limits, prevent abuse, give support and improve the service. The legal basis is the
          contract with you and our legitimate interest in keeping the service secure. We do not sell personal
          data, and we do not use your customer data to advertise to anyone.
        </p>
      </Section>

      <Section title="4. Who else handles data">
        <p>We use a small number of service providers, each bound to protect the data:</p>
        <ul className="list-disc space-y-1 pl-5">
          <li>
            hosting and database providers that store the service&apos;s data
            {DATA_LOCATION ? <> (in {DATA_LOCATION})</> : null};
          </li>
          <li>an email delivery provider for sign-in and notification emails;</li>
          <li>Cloudflare Turnstile, which checks that sign-up and sign-in forms are used by people;</li>
          <li>
            services you choose to connect, such as WhatsApp (Meta), property portals or an e-invoicing
            provider. Data you send through them is also handled under their terms.
          </li>
        </ul>
        {DATA_LOCATION ? (
          <p>
            The service&apos;s servers and database, including your customer data and its backups, are in data
            centres in {DATA_LOCATION}, outside the UAE. We transfer it there under the cross-border rules of
            the UAE data protection law, and the data centres are bound by the data protection laws that apply
            where they are. Some other providers listed above may also process data outside the UAE. We
            disclose data to authorities only when the law requires it.
          </p>
        ) : (
          <p>
            Some providers may process data outside the UAE. Where that happens we rely on the safeguards the
            law allows. We disclose data to authorities only when the law requires it.
          </p>
        )}
      </Section>

      <Section title="5. Cookies">
        <p>
          Masaar uses only the cookies and browser storage it needs to keep you signed in and remember your
          language. It does not use advertising cookies.
        </p>
      </Section>

      <Section title="6. How long we keep data">
        <p>
          We keep account and customer data while your company&apos;s account is active. After an account is closed
          we delete its data after a short grace period, and backups expire on their normal cycle. Security and
          audit records, and invoices, may be kept longer where the law requires (for example, UAE tax rules
          require invoices to be kept for several years).
        </p>
      </Section>

      <Section title="7. Your rights">
        <p>
          You can ask to see, correct or delete your personal data, to restrict or object to its use, or to get
          a copy in a portable format. If your details are in a company&apos;s customer data (for example, you are
          one of its leads), please contact that company first; we will help them answer you. You can also
          complain to the UAE Data Office.
        </p>
      </Section>

      <Section title="8. Security">
        <p>
          Data is sent over encrypted connections, each company&apos;s data is kept separate from other companies&apos;,
          passwords are hashed, and access is limited and logged. Two-factor sign-in is available. No system is
          perfectly secure; if a breach affects your data, we will tell you as the law requires.
        </p>
      </Section>

      <Section title="9. Changes and contact">
        <p>
          We may update this policy and will notify administrators of important changes. For privacy questions
          or requests: <Contact />.
        </p>
      </Section>
    </LegalPage>
  )
}
