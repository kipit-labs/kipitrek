import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'

import { PageHeader } from '@/features/layout/PageHeader'

/** The demo's route planner: what it is, and why it isn't here. */
export function DemoPlan() {
  const { t } = useTranslation()
  return (
    <div className="flex h-full flex-col">
      <PageHeader crumbs={[{ label: t('nav.plan') }]} />
      <main className="mx-auto max-w-md space-y-3 px-4 py-16 text-center text-sm">
        <p>{t('demo.plan')}</p>
        <Link to="/hikes" className="underline underline-offset-4">
          {t('demo.planned')}
        </Link>
      </main>
    </div>
  )
}
