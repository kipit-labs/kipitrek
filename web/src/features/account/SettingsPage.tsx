import { Download, ExternalLink } from 'lucide-react'
import { useTheme } from 'next-themes'
import type { ComponentType } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, Navigate, NavLink, useParams } from 'react-router'
import { toast } from 'sonner'

import {
  Agents,
  AtProvider,
  DeleteAccount,
  EmailSection,
  PasswordSection,
  ProfileSection,
  SecondFactors,
  Sessions,
  useAtProvider,
  useErrorToast,
  useUpdateMe,
} from '@kipit-labs/accounts'
import { Button } from '@kipit-labs/kipitidy/button'
import { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from '@kipit-labs/kipitidy/card'
import { InstallCard } from '@kipit-labs/kipitidy/install-card'
import { PersonAvatar } from '@kipit-labs/kipitidy/person-avatar'
import { VisibilityPicker } from '@kipit-labs/social'
import { PageHeader } from '@/features/layout/PageHeader'
import { useAuthState, useMe, type User } from '@/lib/auth'
import { formatDate } from '@/lib/format'
import { cn } from '@/lib/utils'

import { displayName } from './displayName'
import { settingsSections } from './settingsSections'
import { useKipitidAccount } from './useKipitidAccount'
import { themes } from './themes'

export function SettingsPage() {
  const { t } = useTranslation()
  const { section = 'profile' } = useParams()
  const me = useMe()
  const state = useAuthState().data
  const atProvider = useAtProvider()
  const kipitidAccount = useKipitidAccount()
  const current = settingsSections.find((s) => s.value === section)
  if (!current) return <Navigate to="/settings" replace />

  return (
    <div className="flex h-full flex-col">
      <PageHeader
        crumbs={[{ label: t('settings.title'), to: '/settings' }, { label: t(`settings.sections.${current.value}`) }]}
      >
        <SectionNav />
      </PageHeader>
      <div className="flex min-h-0 flex-1 flex-col">
        <main data-page-scroll className="flex-1 overflow-y-auto">
          {me.data && (
            <div className="mx-auto max-w-2xl space-y-4 p-4">
              <h1 className="sr-only">{t(`settings.sections.${current.value}`)}</h1>
              {current.value === 'profile' &&
                (kipitidAccount ? (
                  <ProfileAtKipitidCard user={me.data} account={kipitidAccount} />
                ) : (
                  <ProfileSection>
                    <ProfileSettings user={me.data} />
                  </ProfileSection>
                ))}
              {current.value === 'profile' && !state?.localOff && !atProvider && <EmailSection />}
              {current.value === 'profile' && (
                <InstallCard
                  title={t('install.title')}
                  description={t('install.description')}
                  iosDescription={t('install.ios')}
                  installLabel={t('install.install')}
                  failedLabel={t('errors.generic')}
                />
              )}
              {current.value === 'security' && (
                <>
                  {!state?.passwordsOff && !state?.localOff && !atProvider && <PasswordSection />}
                  {atProvider ? <AtProvider /> : <SecondFactors />}
                  <Sessions />
                  <Agents />
                </>
              )}
              {current.value === 'preferences' && <ThemeCard />}
              {current.value === 'account' && (
                <>
                  <ExportCard />
                  {/* An account the provider signs in only leaves kipitrek: the package says so (leave*). */}
                  <DeleteAccount />
                </>
              )}
            </div>
          )}
        </main>
      </div>
    </div>
  )
}

/** kipitrek's own settings, under the name and language: who sees the hikes. */
function ProfileSettings({ user }: { user: User }) {
  const { t } = useTranslation()
  const update = useUpdateMe<User>(useErrorToast()(t('settings.visibilityFailed')))
  return (
    <>
      <VisibilityPicker
        of="profile"
        describe="all"
        legend={t('settings.visibilityLabel')}
        value={user.visibility}
        onChange={(visibility) =>
          visibility !== user.visibility &&
          update.mutate({ visibility }, { onSuccess: () => toast.success(t('settings.visibilityUpdated')) })
        }
        disabled={update.isPending}
      />
      <p className="text-muted-foreground text-sm">{t('settings.memberSince', { date: formatDate(user.createdAt) })}</p>
    </>
  )
}

/** Tabs over the content, lined up with it. On phones they share the width and drop their icons to fit. */
function SectionNav() {
  const { t } = useTranslation()
  return (
    <nav aria-label={t('settings.title')}>
      <div className="mx-auto flex max-w-2xl px-2 sm:gap-1 sm:px-4">
        {settingsSections.map(({ value, path, icon: Icon }) => (
          <NavLink
            key={value}
            to={path}
            end
            className={({ isActive }) =>
              cn(
                'focus-visible:ring-ring/50 -mb-px flex min-w-0 flex-auto items-center justify-center gap-2 border-b-2 px-1 py-2.5 text-sm font-medium whitespace-nowrap outline-none focus-visible:ring-3 sm:flex-none sm:px-3',
                isActive
                  ? 'border-primary text-foreground'
                  : 'text-muted-foreground hover:text-foreground border-transparent',
              )
            }
          >
            <Icon className="size-4 max-sm:hidden" />
            <span className="truncate">{t(`settings.sections.${value}`)}</span>
          </NavLink>
        ))}
      </div>
    </nav>
  )
}

/** kipitid's accounts have their profile on kipitid's account page, for every app: this one shows it and links there. */
function ProfileAtKipitidCard({ user, account }: { user: User; account: string }) {
  const { t } = useTranslation()
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('settings.profile')}</CardTitle>
        <CardDescription>{t('settings.profileAtKipitid', { provider: new URL(account).host })}</CardDescription>
      </CardHeader>
      <CardContent className="flex items-center gap-4">
        <PersonAvatar person={{ id: user.id, name: displayName(user) }} className="size-16 shrink-0" />
        <div className="min-w-0 space-y-0.5">
          <p className="truncate font-medium">{displayName(user)}</p>
          <p className="text-muted-foreground truncate text-sm">{user.email}</p>
          <p className="text-muted-foreground text-sm">{t('settings.memberSince', { date: formatDate(user.createdAt) })}</p>
        </div>
      </CardContent>
      <CardFooter className="flex-wrap justify-end gap-2">
        {/* Stacked full width on phones, where they don't fit side by side. */}
        <Button asChild variant="outline" className="max-sm:w-full">
          <Link to={`/u/${user.id}`}>{t('settings.viewProfile')}</Link>
        </Button>
        <Button asChild className="max-sm:w-full">
          <a href={account}>
            <ExternalLink />
            {t('settings.profileAndAccount')}
          </a>
        </Button>
      </CardFooter>
    </Card>
  )
}

function ExportCard() {
  const { t } = useTranslation()
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('settings.export')}</CardTitle>
        <CardDescription>{t('settings.exportDescription')}</CardDescription>
      </CardHeader>
      <CardFooter className="justify-end">
        <Button asChild variant="outline">
          <a href="/api/hikes/export" download>
            <Download />
            {t('settings.exportButton')}
          </a>
        </Button>
      </CardFooter>
    </Card>
  )
}

function ThemeCard() {
  const { t } = useTranslation()
  const { theme, setTheme } = useTheme()
  const themeOptions: Option<string>[] = themes.map(({ value, icon }) => ({
    value,
    label: t(`theme.${value}`),
    description: t(`theme.${value}Description`),
    icon,
  }))

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('settings.theme')}</CardTitle>
      </CardHeader>
      <CardContent>
        <OptionCards label={t('settings.theme')} options={themeOptions} value={theme ?? 'system'} onChange={setTheme} />
      </CardContent>
    </Card>
  )
}

type Option<T> = { value: T; label: string; description: string; icon: ComponentType<{ className?: string }> }

/** A radio group of cards, each with an icon, a label and a description. */
function OptionCards<T extends string>({
  label,
  options,
  value,
  onChange,
  disabled,
}: {
  label: string
  options: Option<T>[]
  value: T
  onChange: (value: T) => void
  disabled?: boolean
}) {
  return (
    <div role="radiogroup" aria-label={label} className="grid gap-2 sm:grid-cols-3">
      {options.map(({ value: v, label, description, icon: Icon }) => {
        const checked = value === v
        return (
          <button
            key={v}
            type="button"
            role="radio"
            aria-checked={checked}
            disabled={disabled}
            onClick={() => onChange(v)}
            className={cn(
              'hover:bg-muted/50 focus-visible:ring-ring/50 flex flex-col gap-1 rounded-lg border p-3 text-left outline-none focus-visible:ring-3 disabled:opacity-60',
              checked && 'border-primary bg-primary/5 ring-primary ring-1',
            )}
          >
            <span className="flex items-center gap-2 text-sm font-medium">
              <Icon className="size-4" />
              {label}
            </span>
            {description && <span className="text-muted-foreground text-xs">{description}</span>}
          </button>
        )
      })}
    </div>
  )
}
