import { QueryClient, QueryClientProvider, useQueryClient } from '@tanstack/react-query'
import { ThemeProvider } from 'next-themes'
import type { ReactNode } from 'react'
import { BrowserRouter, Navigate, Route, Routes, useNavigate } from 'react-router'

import { Toaster } from '@kipit-labs/kipitidy/sonner'
import { SocialProvider } from '@kipit-labs/social'
import { TooltipProvider } from '@kipit-labs/kipitidy/tooltip'
import { displayName } from '@/features/account/displayName'
import { SettingsPage } from '@/features/account/SettingsPage'
import { useAccountLanguage } from '@/features/account/useLanguage'
import { AdminPage } from '@/features/admin/AdminPage'
import { AdminUserPage } from '@/features/admin/AdminUserPage'
import { AuthPage } from '@/features/auth/AuthPage'
import { ForgotPasswordPage } from '@/features/auth/ForgotPasswordPage'
import { LinkAccountPage } from '@/features/auth/LinkAccountPage'
import { ResetPasswordPage } from '@/features/auth/ResetPasswordPage'
import { useMe } from '@/features/auth/useAuth'
import { VerifyEmailPage } from '@/features/auth/VerifyEmailPage'
import { CalendarPage } from '@/features/calendar/CalendarPage'
import { HikePage } from '@/features/hike-detail/HikePage'
import { HikesPage } from '@/features/hikes/HikesPage'
import { MapPage } from '@/features/hikes/MapPage'
import { AppLayout } from '@/features/layout/AppLayout'
import { GuestLayout } from '@/features/layout/GuestLayout'
import { FriendsPage } from '@/features/social/FriendsPage'
import { RecordPage } from '@/features/record/RecordPage'
import { UserProfilePage } from '@/features/social/UserProfilePage'
import { FeedPage } from '@/features/social/FeedPage'
import { StatsPage } from '@/features/stats/StatsPage'
import { api, ApiError } from '@/lib/api'

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: (count, err) => !(err instanceof ApiError && err.status < 500) && count < 2,
      refetchOnWindowFocus: false,
    },
  },
})

export default function App() {
  return (
    <ThemeProvider attribute="class" defaultTheme="system" enableSystem disableTransitionOnChange>
      <QueryClientProvider client={queryClient}>
        <AccountLanguage />
        <TooltipProvider>
          <BrowserRouter>
            <Social>
              <Routes>
                <Route path="/login" element={<GuestOnly><AuthPage mode="login" /></GuestOnly>} />
                <Route path="/register" element={<GuestOnly><AuthPage mode="register" /></GuestOnly>} />
                {/* Not guest-only: emailed links may be opened while signed in as someone else. */}
                <Route path="/verify" element={<VerifyEmailPage />} />
                <Route path="/reset-password" element={<ResetPasswordPage />} />
                <Route path="/forgot-password" element={<ForgotPasswordPage />} />
                {/* Where the provider's sign-in lands when its email is an account's made here. */}
                <Route path="/link-account" element={<LinkAccountPage />} />
                <Route element={<RequireAuth><AppLayout /></RequireAuth>}>
                  <Route path="/" element={<MapPage />} />
                  <Route path="/hikes" element={<HikesPage />} />
                  <Route path="/record" element={<RecordPage />} />
                  <Route path="/calendar" element={<CalendarPage />} />
                  <Route path="/stats" element={<StatsPage />} />
                  <Route path="/feed" element={<FeedPage />} />
                  <Route path="/settings" element={<SettingsPage />} />
                  <Route path="/settings/:section" element={<SettingsPage />} />
                  <Route path="/friends" element={<FriendsPage />} />
                  <Route path="/admin" element={<AdminOnly><AdminPage /></AdminOnly>} />
                  <Route path="/admin/users/:id" element={<AdminOnly><AdminUserPage /></AdminOnly>} />
                </Route>
                {/* Shared with signed-out visitors when the owner's profile is public. */}
                <Route element={<AnyLayout />}>
                  <Route path="/u/:id" element={<UserProfilePage />} />
                  <Route path="/hikes/:id" element={<HikePage />} />
                </Route>
                <Route path="*" element={<Navigate to="/" replace />} />
              </Routes>
            </Social>
          </BrowserRouter>
          {/* Above the buttons floating at the bottom of a page on a phone: comments, the map's hike list. */}
          <Toaster richColors mobileOffset={{ bottom: 'calc(env(safe-area-inset-bottom) + 4rem)' }} />
        </TooltipProvider>
      </QueryClientProvider>
    </ThemeProvider>
  )
}

function AccountLanguage() {
  useAccountLanguage()
  return null
}

/** The shared friends, kudos and comments UI, on kipitrek's routes and session. */
function Social({ children }: { children: ReactNode }) {
  const me = useMe()
  const navigate = useNavigate()
  const qc = useQueryClient()
  return (
    <SocialProvider
      apiBase="/api/social"
      appName="kipitrek"
      href={(person) => `/u/${person.id}`}
      viewerId={me.data?.id}
      signInHref="/login"
      navigate={navigate}
      // Kudos and comment counts show in the feed and on hikes, friendships decide which hikes show: all under ['hikes'].
      onChange={() => qc.invalidateQueries({ queryKey: ['hikes'] })}
      // The package's URLs carry /api, which api() adds.
      fetcher={(url, init) => api(url.replace(/^\/api/, ''), init)}
      displayName={displayName}
    >
      {children}
    </SocialProvider>
  )
}

function RequireAuth({ children }: { children: ReactNode }) {
  const me = useMe()
  if (me.isPending) return null
  if (!me.data) return <Navigate to="/login" replace />
  return children
}

/** Nested in RequireAuth, so the user is known. */
function AdminOnly({ children }: { children: ReactNode }) {
  const me = useMe()
  if (!me.data?.isAdmin) return <Navigate to="/" replace />
  return children
}

function AnyLayout() {
  const me = useMe()
  if (me.isPending) return null
  return me.data ? <AppLayout /> : <GuestLayout />
}

function GuestOnly({ children }: { children: ReactNode }) {
  const me = useMe()
  if (me.isPending) return null
  if (me.data) return <Navigate to="/" replace />
  return children
}
