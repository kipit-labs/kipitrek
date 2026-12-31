import { Download } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { AccountPage, Setting, useErrorToast, useUpdateMe, type Account as BaseAccount } from '@kipit-labs/accounts'
import { Button } from '@kipit-labs/kipitidy/button'
import { InstallCard } from '@kipit-labs/kipitidy/install-card'
import { SettingsGroup } from '@kipit-labs/kipitidy/settings-group'
import { ThemeSelect } from '@kipit-labs/kipitidy/theme-select'
import { AppVisibility, VisibilityPicker } from '@kipit-labs/social'
import { useMe, type User, type Visibility } from '@/lib/auth'

import { useKipitidAccount } from './useKipitidAccount'

/** The account: the person's profile with the theme and who sees their hikes, how they sign in, their devices and
 * agents, their data and the deletion. */
export function Account() {
  const { t } = useTranslation()
  const me = useMe()
  return (
    <AccountPage
      profile={
        <>
          <Setting label={t('settings.theme')}>
            <ThemeSelect size="sm" />
          </Setting>
          {me.data && <WhoSees user={me.data} />}
        </>
      }
    >
      {import.meta.env.MODE !== 'demo' && (
        <InstallCard
          title={t('install.title')}
          description={t('install.description')}
          iosDescription={t('install.ios')}
          installLabel={t('install.install')}
          failedLabel={t('errors.generic')}
        />
      )}
      <SettingsGroup title={t('settings.data')} description={t('settings.exportDescription')}>
        <Setting label={t('settings.exportHikes')}>
          <Button asChild variant="outline" size="sm">
            <a href="/api/hikes/export" download>
              <Download data-icon="inline-start" />
              {t('settings.exportButton')}
            </a>
          </Button>
        </Setting>
      </SettingsGroup>
    </AccountPage>
  )
}

/** Who sees the hikes: the same as at kipitid unless picked here. */
function WhoSees({ user }: { user: User }) {
  const { t } = useTranslation()
  const update = useUpdateMe<BaseAccount & { visibility: Visibility | null }>(useErrorToast()(t('settings.visibilityFailed')))
  const atKipitid = !!useKipitidAccount()
  const save = (visibility: Visibility | null) =>
    update.mutate({ visibility }, { onSuccess: () => toast.success(t('settings.visibilityUpdated')) })
  if (!atKipitid || !user.kipitidVisibility)
    return (
      <VisibilityPicker
        of="profile"
        legend={t('settings.visibilityLabel')}
        value={user.visibility}
        onChange={(visibility) => visibility !== user.visibility && save(visibility)}
        disabled={update.isPending}
      />
    )
  return (
    <fieldset>
      <legend className="mb-2 text-sm font-medium">{t('settings.visibilityLabel')}</legend>
      <AppVisibility
        value={user.visibility}
        kipitid={user.kipitidVisibility}
        own={user.visibilityFrom !== 'kipitid'}
        kept={user.visibilityFrom === 'link'}
        onChange={save}
        disabled={update.isPending}
      />
    </fieldset>
  )
}
