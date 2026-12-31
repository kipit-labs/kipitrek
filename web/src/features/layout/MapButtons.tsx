import { SidebarTrigger } from '@kipit-labs/kipitidy/sidebar'
import { NotificationBell } from '@/features/notifications/NotificationBell'

/** The header's buttons, over a map that takes the whole page. Phones have the tab bar for the sidebar. */
export function MapButtons() {
  return (
    <>
      <SidebarTrigger className="bg-background shadow-sm max-md:hidden" variant="outline" />
      <NotificationBell className="bg-background shadow-sm" variant="outline" />
    </>
  )
}
