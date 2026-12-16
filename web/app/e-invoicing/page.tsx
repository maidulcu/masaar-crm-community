import type { Metadata } from 'next'
import { EInvoiceChecker } from '@/components/einvoice-check/EInvoiceChecker'

export const metadata: Metadata = {
  title: 'Free UAE e-invoicing checker | Masaar',
  description:
    'Check if your invoices are ready for UAE e-invoicing (PINT AE) before the 2027 deadline. Free, no sign-up: see what is missing, the document type and the issue deadline.',
}

export default function EInvoicingCheckerPage() {
  return <EInvoiceChecker />
}
