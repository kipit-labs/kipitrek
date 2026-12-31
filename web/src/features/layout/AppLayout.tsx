import {
  Activity,
  CalendarDays,
  ChartColumn,
  Footprints,
  Map as MapIcon,
  Route,
  ScrollText,
  ShieldCheck,
  TableProperties,
  UsersRound,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link, Outlet, useLocation } from 'react-router'

import { isAdmin } from '@kipit-labs/accounts'
import { AppShell, type AppShellGroup, type AppShellItem } from '@kipit-labs/kipitidy/app-shell'
import { SidebarBrand } from '@kipit-labs/kipitidy/sidebar-brand'
import { useIsMobile } from '@kipit-labs/kipitidy/use-mobile'
import { useConnections } from '@kipit-labs/social'
import { DemoBanner } from '@/demo/DemoBanner'
import { NavUser } from '@/features/account/NavUser'
import { UploadDialog } from '@/features/hikes/UploadDialog'
import { useAuthState } from '@/lib/auth'
import { useRecord } from '@/features/record/store'
import { useGps } from '@/features/record/useGps'
import { useStorageAlert } from '@/features/record/useStorageAlert'

import { LogoMark } from './Logo'

/** The signed-in app: a sidebar from md; on phones a bottom tab bar, with the pages it has no room for under More. */
export function AppLayout() {
  const { t } = useTranslation()
  const { pathname } = useLocation()
  const status = useRecord((s) => s.status)
  // Here rather than on the record page, so browsing the app doesn't stop a recording.
  useGps(status === 'recording' || pathname === '/record')
  useStorageAlert(pathname === '/record')
  return (
    <AppShell
      nav={useNav()}
      moreLabel={t('nav.more')}
      navLabel={t('nav.main')}
      skipLabel={t('nav.skip')}
      renderLink={(item, children) => <Link to={item.href}>{children}</Link>}
      header={
        <>
          <SidebarBrand logo={<LogoMark />} name="kipitrek" version={__APP_VERSION__} />
          <UploadDialog />
        </>
      }
      footer={<NavUser />}
      // The inset variant adds an m-2 margin from md up, so the height gives it back.
      className="h-svh overflow-hidden md:h-[calc(100svh-1rem)]"
    >
      {import.meta.env.MODE === 'demo' && <DemoBanner />}
      <div className="relative min-h-0 flex-1">
        <Outlet />
      </div>
    </AppShell>
  )
}

/** The pages opened every day, then the admin's, folded. */
function useNav(): AppShellGroup[] {
  const { t } = useTranslation()
  const { pathname } = useLocation()
  const phone = useIsMobile()
  const state = useAuthState().data
  const requests = useConnections().data?.incoming.length ?? 0
  const recording = useRecord((s) => s.status !== 'idle')

  const page = (href: string, label: string, icon: AppShellItem['icon'], more?: Partial<AppShellItem>): AppShellItem => ({
    href,
    label,
    icon,
    current: pathname === href,
    // A hike is under Hikes; the map and the people have no page under them.
    active: pathname === href || (href === '/hikes' && pathname.startsWith('/hikes/')),
    ...more,
  })
  const waiting = requests > 0 && { badge: requests, badgeLabel: t('nav.friendRequests', { count: requests }) }
  const live = recording && {
    badge: <span className="block size-2 animate-pulse rounded-full bg-red-500" />,
    badgeLabel: t('nav.recording'),
  }
  const planner = state?.planner || import.meta.env.MODE === 'demo'

  return [
    {
      items: [
        page('/', t('nav.map'), MapIcon),
        page('/hikes', t('nav.hikes'), TableProperties),
        page('/record', t('nav.record'), Footprints, { ...live }),
        ...(planner ? [page('/plan', t('nav.plan'), Route, { tab: false })] : []),
        page('/calendar', t('nav.calendar'), CalendarDays, { tab: false }),
        page('/stats', t('nav.stats'), ChartColumn, { tab: false }),
        // On phones a waiting friend request counts here too: More hides Friends.
        page('/feed', t('nav.activity'), Activity, { ...(phone && waiting) }),
        page('/friends', t('nav.friends'), UsersRound, { tab: false, ...waiting }),
      ],
    },
    ...(state?.user && isAdmin(state.user)
      ? [
          {
            label: t('nav.admin'),
            fold: true,
            items: [
              page('/admin', t('nav.people'), ShieldCheck, { tab: false }),
              page('/admin/audit', t('nav.audit'), ScrollText, { tab: false }),
            ],
          },
        ]
      : []),
  ]
}
