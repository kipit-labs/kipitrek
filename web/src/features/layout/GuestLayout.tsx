import { useTranslation } from 'react-i18next'
import { Link, Outlet } from 'react-router'

import { Button } from '@kipit-labs/kipitidy/button'
import { LanguageSwitcher } from '@/features/account/LanguageSwitcher'

import { Logo } from './Logo'

/** Chrome for pages that signed-out visitors can open, like public profiles. */
export function GuestLayout() {
  const { t } = useTranslation()
  return (
    <div className="flex h-svh flex-col">
      <header className="flex items-center justify-between gap-2 border-b px-4 py-2">
        {/* A full page load: the home page is served by the server, not the app. */}
        <a href={import.meta.env.BASE_URL}>
          <Logo className="text-lg" />
        </a>
        <div className="flex items-center gap-2">
          <LanguageSwitcher />
          <Button asChild variant="ghost" size="sm">
            <Link to="/login">{t('common.signIn')}</Link>
          </Button>
          <Button asChild size="sm">
            <Link to="/register">{t('common.createAccount')}</Link>
          </Button>
        </div>
      </header>
      <main className="min-h-0 flex-1">
        <Outlet />
      </main>
    </div>
  )
}
