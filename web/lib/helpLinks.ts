// Which help article each part of the app opens from the "?" button in the page header. The
// longest matching path prefix wins. Slugs are files in content/help.
const LINKS: [string, string][] = [
  ['/dashboard', 'getting-started'],
  ['/pipeline', 'leads-and-pipeline'],
  ['/settings/pipeline', 'leads-and-pipeline'],
  ['/settings/lead-rotation', 'leads-and-pipeline'],
  ['/reports/lead-sources', 'leads-and-pipeline'],
  ['/contacts', 'contacts-and-import'],
  ['/organisations', 'contacts-and-import'],
  ['/import-export', 'contacts-and-import'],
  ['/settings/custom-fields', 'contacts-and-import'],
  ['/deals', 'deals-offers-commissions'],
  ['/offers', 'deals-offers-commissions'],
  ['/commissions', 'deals-offers-commissions'],
  ['/invoices', 'invoices-and-vat'],
  ['/settings/einvoicing', 'e-invoicing'],
  ['/inbox', 'whatsapp-inbox'],
  ['/settings/inbox', 'whatsapp-inbox'],
  ['/settings/whatsapp', 'connect-whatsapp'],
  ['/broadcasts', 'broadcasts-and-templates'],
  ['/message-templates', 'broadcasts-and-templates'],
  ['/rentals', 'rentals-and-leases'],
  ['/tenants', 'rentals-and-leases'],
  ['/leases', 'rentals-and-leases'],
  ['/lease-templates', 'rentals-and-leases'],
  ['/renewals', 'rentals-and-leases'],
  ['/renewal-templates', 'rentals-and-leases'],
  ['/payments', 'rent-payments-and-cheques'],
  ['/cheques', 'rent-payments-and-cheques'],
  ['/settings/property', 'rent-payments-and-cheques'],
  ['/maintenance', 'maintenance-and-inspections'],
  ['/inspections', 'maintenance-and-inspections'],
  ['/admin/users', 'team-and-roles'],
  ['/settings/security', 'team-and-roles'],
  ['/approvals', 'team-and-roles'],
  ['/settings/approvals', 'team-and-roles'],
  ['/settings/api-keys', 'api-and-webhooks'],
  ['/settings/webhooks', 'api-and-webhooks'],
  ['/settings/api', 'api-and-webhooks'],
  ['/tasks', 'tasks-and-calendar'],
  ['/calendar', 'tasks-and-calendar'],
  ['/notifications', 'tasks-and-calendar'],
]

/** The help article for an app path, or undefined. */
export function helpFor(pathname: string): string | undefined {
  let best: [string, string] | undefined
  for (const l of LINKS) {
    if ((pathname === l[0] || pathname.startsWith(l[0] + '/')) && (!best || l[0].length > best[0].length)) best = l
  }
  return best?.[1]
}
