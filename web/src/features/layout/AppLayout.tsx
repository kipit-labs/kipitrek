import { Activity, CalendarDays, ChartColumn, Footprints, Map as MapIcon, Route, TableProperties, UsersRound } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { NavLink, Outlet, useLocation } from 'react-router'

import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarInset,
  SidebarMenu,
  SidebarMenuBadge,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarProvider,
  useSidebar,
} from '@kipit-labs/kipitidy/sidebar'
import { SidebarBrand } from '@kipit-labs/kipitidy/sidebar-brand'
import { useConnections } from '@kipit-labs/social'
import { DemoBanner } from '@/demo/DemoBanner'
import { NavUser } from '@/features/account/NavUser'
import { UploadDialog } from '@/features/hikes/UploadDialog'
import { useAuthState } from '@/lib/auth'
import { useRecord } from '@/features/record/store'
import { useGps } from '@/features/record/useGps'
import { useStorageAlert } from '@/features/record/useStorageAlert'

import { LogoMark } from './Logo'

// Your own hikes, then what friends share; labels are under nav.
const groups = [
  {
    label: 'yourHikes',
    items: [
      { to: '/', label: 'map', icon: MapIcon },
      { to: '/hikes', label: 'hikes', icon: TableProperties },
      { to: '/plan', label: 'plan', icon: Route },
      { to: '/record', label: 'record', icon: Footprints },
      { to: '/calendar', label: 'calendar', icon: CalendarDays },
      { to: '/stats', label: 'stats', icon: ChartColumn },
    ],
  },
  {
    label: 'social',
    items: [
      { to: '/feed', label: 'activity', icon: Activity },
      { to: '/friends', label: 'friends', icon: UsersRound },
    ],
  },
] as const

export function AppLayout() {
  const { t } = useTranslation()
  const { pathname } = useLocation()
  const status = useRecord((s) => s.status)
  // Here rather than on the record page, so browsing the app doesn't stop a recording.
  useGps(status === 'recording' || pathname === '/record')
  useStorageAlert(pathname === '/record')
  return (
    <SidebarProvider>
      <Sidebar variant="inset">
        <SidebarHeader className="gap-3">
          <SidebarBrand logo={<LogoMark />} name="kipitrek" version={__APP_VERSION__} />
          <UploadDialog />
        </SidebarHeader>
        <SidebarContent>
          {groups.map((group) => (
            <SidebarGroup key={group.label}>
              <SidebarGroupLabel>{t(`nav.${group.label}`)}</SidebarGroupLabel>
              <SidebarGroupContent>
                <ViewNav items={group.items} />
              </SidebarGroupContent>
            </SidebarGroup>
          ))}
        </SidebarContent>
        <SidebarFooter>
          <NavUser />
        </SidebarFooter>
      </Sidebar>

      {/* The inset variant adds an m-2 margin from md up, so the height gives it back. */}
      <SidebarInset className="relative h-svh overflow-hidden md:h-[calc(100svh-1rem)]">
        {import.meta.env.MODE === 'demo' ? (
          <div className="flex h-full flex-col">
            <DemoBanner />
            <div className="relative min-h-0 flex-1">
              <Outlet />
            </div>
          </div>
        ) : (
          <Outlet />
        )}
      </SidebarInset>
    </SidebarProvider>
  )
}

function ViewNav({ items }: { items: (typeof groups)[number]['items'] }) {
  const { t } = useTranslation()
  const { pathname } = useLocation()
  const { setOpenMobile } = useSidebar()
  const requests = useConnections().data?.incoming.length ?? 0
  const recording = useRecord((s) => s.status !== 'idle')
  const planner = useAuthState().data?.planner
  const shown = items.filter(({ to }) => to !== '/plan' || planner || import.meta.env.MODE === 'demo')

  return (
    <SidebarMenu>
      {shown.map(({ to, label, icon: Icon }) => (
        <SidebarMenuItem key={to}>
          <SidebarMenuButton asChild isActive={pathname === to}>
            <NavLink to={to} onClick={() => setOpenMobile(false)}>
              <Icon />
              {t(`nav.${label}`)}
            </NavLink>
          </SidebarMenuButton>
          {to === '/record' && recording && (
            <SidebarMenuBadge aria-label={t('nav.recording')}>
              <span className="size-2 animate-pulse rounded-full bg-red-500" />
            </SidebarMenuBadge>
          )}
          {to === '/friends' && requests > 0 && (
            <SidebarMenuBadge aria-label={t('nav.friendRequests', { count: requests })}>{requests}</SidebarMenuBadge>
          )}
        </SidebarMenuItem>
      ))}
    </SidebarMenu>
  )
}
