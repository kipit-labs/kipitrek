import { Languages, LogOut, Settings, Shield, SunMoon, UserRound } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'

import {
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
} from '@kipit-labs/kipitidy/dropdown-menu'
import { useSidebar } from '@kipit-labs/kipitidy/sidebar'
import { SidebarUser } from '@kipit-labs/kipitidy/sidebar-user'
import { isAdmin, useErrorToast, useSignOut } from '@kipit-labs/accounts'
import { usePicture } from '@kipit-labs/social'
import { useMe } from '@/lib/auth'

import { displayName } from './displayName'
import { LanguageSwitcher } from './LanguageSwitcher'
import { settingsSections } from './settingsSections'
import { ThemeSwitcher } from './ThemeSwitcher'
import { useKipitidAccount } from './useKipitidAccount'

const itemClass = 'gap-2 px-2 py-2'

export function NavUser() {
  const { t } = useTranslation()
  const me = useMe()
  const picture = usePicture()
  const logout = useSignOut(useErrorToast()())
  const { setOpenMobile } = useSidebar()
  // kipitid's accounts pick their language on its account page.
  const languageHere = !useKipitidAccount()

  if (!me.data) return null
  const user = me.data

  return (
    <SidebarUser
      person={{ id: user.id, avatarId: user.avatarId, name: displayName(user) }}
      src={picture(user)}
      detail={user.email}
      label={`${displayName(user)}, ${user.email}`}
    >
      <DropdownMenuGroup>
        <DropdownMenuItem asChild className={itemClass}>
          <Link to={`/u/${user.id}`} onClick={() => setOpenMobile(false)}>
            <UserRound />
            {t('nav.profile')}
          </Link>
        </DropdownMenuItem>
        {/* Straight to a part of Settings, e.g. to sign out a lost device. */}
        <DropdownMenuSub>
          <DropdownMenuSubTrigger className={itemClass}>
            <Settings />
            {t('nav.settings')}
          </DropdownMenuSubTrigger>
          <DropdownMenuSubContent className="min-w-44">
            {settingsSections.map(({ value, path, icon: Icon }) => (
              <DropdownMenuItem key={value} asChild className={itemClass}>
                <Link to={path} onClick={() => setOpenMobile(false)}>
                  <Icon />
                  {t(`settings.sections.${value}`)}
                </Link>
              </DropdownMenuItem>
            ))}
          </DropdownMenuSubContent>
        </DropdownMenuSub>
        {isAdmin(user) && (
          <DropdownMenuItem asChild className={itemClass}>
            <Link to="/admin" onClick={() => setOpenMobile(false)}>
              <Shield />
              {t('nav.admin')}
            </Link>
          </DropdownMenuItem>
        )}
        <div className="flex items-center gap-2 px-2 py-1 text-sm">
          <SunMoon className="text-muted-foreground size-4" />
          {t('nav.theme')}
          <ThemeSwitcher className="ml-auto" />
        </div>
        {languageHere && (
          <div className="flex items-center gap-2 px-2 py-1 text-sm">
            <Languages className="text-muted-foreground size-4" />
            {t('nav.language')}
            <LanguageSwitcher className="ml-auto" />
          </div>
        )}
      </DropdownMenuGroup>
      <DropdownMenuSeparator />
      <DropdownMenuItem variant="destructive" className={itemClass} onClick={() => logout.mutate()}>
        <LogOut />
        {t('nav.logOut')}
      </DropdownMenuItem>
    </SidebarUser>
  )
}
