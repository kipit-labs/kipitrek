import { Navigate, Outlet } from 'react-router'

import { AdminGate, isAdmin } from '@kipit-labs/accounts'
import { useMe } from '@/lib/auth'

/**
 * The admin's pages, the accounts package's people and audit log. They need a second factor (ADMIN_MFA), passed within
 * the last minutes: the gate asks for it first.
 */
export function AdminLayout() {
  const me = useMe()
  if (!me.data || !isAdmin(me.data)) return <Navigate to="/" replace />
  return (
    <AdminGate>
      <Outlet />
    </AdminGate>
  )
}
