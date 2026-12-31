import { ShieldCheck } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useLocation } from 'react-router'

import type { AccountsPageParts } from '@kipit-labs/accounts'
import { LinkCard } from '@kipit-labs/kipitidy/link-card'
import { useAuthState } from '@/lib/auth'
import { cn } from '@/lib/utils'

import { PageHeader } from './PageHeader'

/** How the accounts package lays out its signed-in pages: the account, the people, the audit log. */
export function AccountsLayout({ title, description, actions, children }: AccountsPageParts) {
  const { t } = useTranslation()
  const admin = useLocation().pathname.startsWith('/admin')
  return (
    <div className="flex h-full flex-col">
      <PageHeader crumbs={[{ label: title }]} actions={actions} />
      <main data-page-scroll className="flex-1 overflow-y-auto">
        <div className={cn('mx-auto space-y-6 px-4 py-6', admin ? 'max-w-5xl' : 'max-w-2xl')}>
          {import.meta.env.MODE === 'demo' && <p className="text-sm font-medium">{t('demo.account')}</p>}
          {admin && <AdminAtKipitid />}
          {description && <p className="text-muted-foreground text-sm">{description}</p>}
          {children}
        </div>
      </main>
    </div>
  )
}

/** kipitid's accounts are managed on kipitid's admin pages: what an admin does here stays on kipitrek. */
function AdminAtKipitid() {
  const { t } = useTranslation()
  const state = useAuthState().data
  if (!state?.kipitid || !state.oidc) return null
  const provider = new URL(state.oidc).host
  return (
    <LinkCard
      href={`${state.oidc.replace(/\/$/, '')}/admin`}
      icon={ShieldCheck}
      heading={t('admin.manageAtKipitid', { provider })}
      description={t('admin.atKipitid', { provider })}
    />
  )
}
