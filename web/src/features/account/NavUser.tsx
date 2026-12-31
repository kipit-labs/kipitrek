import { LogOut, UserCog, UserRound } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'

import { DropdownMenuItem, DropdownMenuSeparator } from '@kipit-labs/kipitidy/dropdown-menu'
import { useSidebar } from '@kipit-labs/kipitidy/sidebar'
import { SidebarUser } from '@kipit-labs/kipitidy/sidebar-user'
import { useErrorToast, useSignOut } from '@kipit-labs/accounts'
import { usePicture } from '@kipit-labs/social'
import { useMe } from '@/lib/auth'

import { displayName } from './displayName'

/** Who is signed in, at the bottom of the sidebar: their profile, their account, and signing out. */
export function NavUser() {
  const { t } = useTranslation()
  const user = useMe().data
  const picture = usePicture()
  const signOut = useSignOut(useErrorToast()())
  const { setOpenMobile } = useSidebar()
  if (!user) return null

  return (
    <SidebarUser
      person={{ id: user.id, avatarId: user.avatarId, name: displayName(user) }}
      src={picture(user)}
      detail={user.email}
      label={`${displayName(user)}, ${user.email}`}
    >
      <DropdownMenuItem asChild onSelect={() => setOpenMobile(false)}>
        <Link to={`/u/${user.id}`}>
          <UserRound />
          {t('nav.profile')}
        </Link>
      </DropdownMenuItem>
      <DropdownMenuItem asChild onSelect={() => setOpenMobile(false)}>
        <Link to="/settings">
          <UserCog />
          {t('nav.account')}
        </Link>
      </DropdownMenuItem>
      <DropdownMenuSeparator />
      <DropdownMenuItem variant="destructive" onSelect={() => signOut.mutate()}>
        <LogOut />
        {t('nav.signOut')}
      </DropdownMenuItem>
    </SidebarUser>
  )
}
