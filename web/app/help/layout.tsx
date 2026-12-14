'use client'
import { useEffect } from 'react'
import { useAuthStore } from '@/store/auth'
import { Sidebar } from '@/components/layout/Sidebar'
import DemoBanner from '@/components/layout/DemoBanner'
import DemoUpgradeModal from '@/components/layout/DemoUpgradeModal'

// The help pages are public: anyone can read them, so the articles are rendered on the server
// for everyone. Signed-in users get them inside the app shell, with the sidebar.
export default function HelpLayout({ children }: { children: React.ReactNode }) {
  const { token, ready, init } = useAuthStore()
  useEffect(() => { init() }, [init])

  if (ready && token) {
    return (
      <div className="flex min-h-screen bg-surface-50">
        <Sidebar />
        <div className="flex-1 flex flex-col min-w-0 overflow-hidden">
          <DemoBanner />
          {children}
        </div>
        <DemoUpgradeModal />
      </div>
    )
  }
  return <div className="min-h-screen flex flex-col bg-surface-50">{children}</div>
}
