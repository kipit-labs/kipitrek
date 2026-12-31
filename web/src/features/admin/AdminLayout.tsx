import { ExternalLink } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Navigate, Outlet, useLocation } from 'react-router'

import { AdminGate, isAdmin } from '@kipit-labs/accounts'
import { Button } from '@kipit-labs/kipitidy/button'
import { PageHeader } from '@/features/layout/PageHeader'
import { useAuthState, useMe } from '@/lib/auth'

/**
 * The admin's pages, the accounts package's people, invites and audit log, in kipitrek's page frame. They need a second factor (ADMIN_MFA),
 * passed within the last minutes: the gate asks for it first. Connected to kipitid, they say what is managed there.
 */
export function AdminLayout() {
  const { t } = useTranslation()
  const { pathname } = useLocation()
  const me = useMe()
  const state = useAuthState().data
  if (!me.data || !isAdmin(me.data)) return <Navigate to="/" replace />
  const page = ({ '/admin/invites': 'invites', '/admin/audit': 'audit' } as const)[pathname]
  // Not plain strings: the package's pages have their own h1, the header must not add one.
  const crumbs = page
    ? [{ label: t('nav.admin'), to: '/admin' }, { label: <>{t(`nav.${page}`)}</> }]
    : [{ label: <>{t('nav.admin')}</> }]
  return (
    <div className="flex h-full flex-col">
      <PageHeader crumbs={crumbs} />
      <main data-page-scroll className="flex-1 overflow-y-auto">
        <div className="mx-auto max-w-5xl space-y-4 p-4">
          {import.meta.env.MODE === 'demo' && <p className="text-sm font-medium">{t('demo.account')}</p>}
          {state?.kipitid && state.oidc && <AtKipitid issuer={state.oidc} />}
          <AdminGate>
            <Outlet />
          </AdminGate>
        </div>
      </main>
    </div>
  )
}

/** kipitid's accounts are managed on kipitid's admin pages: what an admin does here stays on kipitrek. */
function AtKipitid({ issuer }: { issuer: string }) {
  const { t } = useTranslation()
  const provider = new URL(issuer).host
  return (
    <div className="flex flex-col gap-3 rounded-lg border p-3 text-sm sm:flex-row sm:items-center">
      <p className="text-muted-foreground flex-1">{t('admin.atKipitid', { provider })}</p>
      <Button asChild variant="outline" size="sm">
        <a href={`${issuer.replace(/\/$/, '')}/admin`}>
          <ExternalLink />
          {t('admin.manageAtKipitid', { provider })}
        </a>
      </Button>
    </div>
  )
}
