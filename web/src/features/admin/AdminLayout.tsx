import { useTranslation } from 'react-i18next'
import { Navigate, Outlet, useLocation } from 'react-router'

import { AdminGate, isAdmin } from '@kipit-labs/accounts'
import { PageHeader } from '@/features/layout/PageHeader'
import { useMe } from '@/lib/auth'

/**
 * The admin's pages, the accounts package's people and invites, in kipitrek's page frame. They need a second factor,
 * passed within the last minutes: the gate asks for it first.
 */
export function AdminLayout() {
  const { t } = useTranslation()
  const { pathname } = useLocation()
  const me = useMe()
  if (!me.data || !isAdmin(me.data)) return <Navigate to="/" replace />
  // Not plain strings: the package's pages have their own h1, the header must not add one.
  const crumbs =
    pathname === '/admin'
      ? [{ label: <>{t('nav.admin')}</> }]
      : [{ label: t('nav.admin'), to: '/admin' }, { label: <>{t('nav.invites')}</> }]
  return (
    <div className="flex h-full flex-col">
      <PageHeader crumbs={crumbs} />
      <main className="flex-1 overflow-y-auto">
        <div className="mx-auto max-w-4xl p-4">
          <AdminGate>
            <Outlet />
          </AdminGate>
        </div>
      </main>
    </div>
  )
}
