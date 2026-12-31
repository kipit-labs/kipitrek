import { MutationCache, QueryCache, QueryClient, QueryClientProvider, useQueryClient } from '@tanstack/react-query'
import { ThemeProvider } from 'next-themes'
import { useEffect, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { BrowserRouter, Navigate, Route, Routes, useLocation, useNavigate } from 'react-router'

import {
  AcceptInvite,
  AccountsProvider,
  AuditLog,
  ConfirmEmail,
  ConnectAgent,
  ForgotPassword,
  LinkAccount,
  Members,
  NewRecoveryCodes,
  noteSignedOut,
  noteStepUp,
  Register,
  ResetPassword,
  SecondStep,
  Setup,
  SignIn,
  VerifyEmail,
} from '@kipit-labs/accounts'
import { usePageFocus } from '@kipit-labs/kipitidy/page-focus'
import { usePageTitle } from '@kipit-labs/kipitidy/page-title'
import { Toaster } from '@kipit-labs/kipitidy/sonner'
import { SocialProvider } from '@kipit-labs/social'
import { TooltipProvider } from '@kipit-labs/kipitidy/tooltip'
import { DemoPlan } from '@/demo/DemoPlan'
import { Account } from '@/features/account/Account'
import { displayName } from '@/features/account/displayName'
import { LanguageSwitcher } from '@/features/account/LanguageSwitcher'
import { useAccountLanguage } from '@/features/account/useLanguage'
import { AdminLayout } from '@/features/admin/AdminLayout'
import { CalendarPage } from '@/features/calendar/CalendarPage'
import { HikePage } from '@/features/hike-detail/HikePage'
import { HikesPage } from '@/features/hikes/HikesPage'
import { MapPage } from '@/features/hikes/MapPage'
import { AccountsLayout } from '@/features/layout/AccountsLayout'
import { AppLayout } from '@/features/layout/AppLayout'
import { GuestLayout } from '@/features/layout/GuestLayout'
import { Logo } from '@/features/layout/Logo'
import { Theme } from '@/features/layout/Theme'
import { PlanPage } from '@/features/plan/PlanPage'
import { usePlan } from '@/features/plan/store'
import { FriendsPage } from '@/features/social/FriendsPage'
import { RecordPage } from '@/features/record/RecordPage'
import { UserProfilePage } from '@/features/social/UserProfilePage'
import { FeedPage } from '@/features/social/FeedPage'
import { StatsPage } from '@/features/stats/StatsPage'
import { isLanguage, setLanguage } from '@/i18n'
import { ApiError, fetcher } from '@/lib/api'
import { movedLink, useAuthState, useMe } from '@/lib/auth'
import { usePageScroll } from '@/lib/usePageScroll'

// A request answering that the session is gone re-reads the sign-in state, which shows the sign-in; an admin request
// asking for a fresh second factor turns the admin pages to asking for one. Each mutation shows its own error.
const onError = (err: Error) => {
  noteSignedOut(queryClient, err)
  noteStepUp(queryClient, err)
}

const queryClient: QueryClient = new QueryClient({
  queryCache: new QueryCache({ onError }),
  mutationCache: new MutationCache({ onError }),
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
        <Theme />
        <TooltipProvider>
          <BrowserRouter basename={import.meta.env.BASE_URL /* the demo's is a folder */}>
            <Accounts>
              <Session />
              <NewRecoveryCodes />
              <Social>
                <AppRoutes />
              </Social>
            </Accounts>
          </BrowserRouter>
          {/* Above the buttons floating at the bottom of a page on a phone: comments, the map's hike list. */}
          <Toaster richColors mobileOffset={{ bottom: 'calc(max(var(--tab-bar-height, 0px), env(safe-area-inset-bottom)) + 4rem)' }} />
        </TooltipProvider>
      </QueryClientProvider>
    </ThemeProvider>
  )
}

/** The tab's name for each page, a label of the menu. */
const titles = {
  '/': 'map',
  '/hikes': 'hikes',
  '/plan': 'plan',
  '/record': 'record',
  '/calendar': 'calendar',
  '/stats': 'stats',
  '/feed': 'activity',
  '/friends': 'friends',
  '/settings': 'account',
  '/admin': 'people',
  '/admin/audit': 'audit',
} as const

/** What the tab says at path: "" on the signed-out pages, undefined on a hike or a profile, which name it themselves. */
function useTitle(path: string) {
  const { t } = useTranslation()
  if (/^\/(hikes|u)\/./.test(path)) return undefined
  const page = titles[path as keyof typeof titles]
  return page ? t(`nav.${page}`) : ''
}

function AppRoutes() {
  const { pathname, search } = useLocation()
  // Here rather than in a layout: a hike opened from a list is under another one, mounted anew.
  usePageFocus(pathname)
  usePageScroll()
  usePageTitle(useTitle(pathname))
  const moved = movedLink(pathname, search)
  if (moved) return <Navigate to={moved} replace />
  return (
    <Routes>
      <Route path="/login" element={<GuestOnly><SignInPage /></GuestOnly>} />
      <Route path="/register" element={<GuestOnly><Register /></GuestOnly>} />
      <Route path="/forgot-password" element={<ForgotPassword />} />
      {/* Not guest-only: emailed links may be opened while signed in as someone else. */}
      <Route path="/verify-email" element={<VerifyEmail />} />
      <Route path="/confirm-email" element={<ConfirmEmail />} />
      <Route path="/reset-password" element={<ResetPassword />} />
      <Route path="/invite" element={<AcceptInvite />} />
      {/* Where the provider's sign-in lands when its email is an account's made here. */}
      <Route path="/link-account" element={<LinkAccount />} />
      {/* Where an AI agent sends the browser: signed out, its request waits behind the sign-in, on this address. */}
      <Route path="/connect-agent" element={<ConnectAgentPage />} />
      <Route element={<RequireAuth><AppLayout /></RequireAuth>}>
        <Route path="/" element={<MapPage />} />
        <Route path="/hikes" element={<HikesPage />} />
        <Route path="/record" element={<RecordPage />} />
        <Route path="/plan" element={<Planner />} />
        <Route path="/calendar" element={<CalendarPage />} />
        <Route path="/stats" element={<StatsPage />} />
        <Route path="/feed" element={<FeedPage />} />
        <Route path="/settings" element={<Account />} />
        {/* The account's parts had pages of their own, as the invites did. */}
        <Route path="/settings/:section" element={<Navigate to="/settings" replace />} />
        <Route path="/friends" element={<FriendsPage />} />
        <Route path="/admin" element={<AdminLayout />}>
          <Route index element={<Members />} />
          <Route path="invites" element={<Navigate to="/admin" replace />} />
          <Route path="audit" element={<AuditLog search={search} />} />
        </Route>
      </Route>
      {/* Shared with signed-out visitors when the owner's profile is public. */}
      <Route element={<AnyLayout />}>
        <Route path="/u/:id" element={<UserProfilePage />} />
        <Route path="/hikes/:id" element={<HikePage />} />
      </Route>
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  )
}

const paths = {
  signIn: '/login',
  audit: (email?: string) => `/admin/audit${email ? `?${new URLSearchParams({ email })}` : ''}`,
}

const onLanguage = (lng: string) => isLanguage(lng) && setLanguage(lng)

/** The accounts package's pages on kipitrek's router and requests; the provider, when there is one, is its home. */
function Accounts({ children }: { children: ReactNode }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const state = useAuthState().data
  const home = state?.oidc
    ? { name: new URL(state.oidc).host, start: '/api/auth/oidc/start', account: state.account }
    : undefined
  return (
    <AccountsProvider
      appName="kipitrek"
      logo={<AuthHeader />}
      navigate={(href, options) => void navigate(href, options)}
      paths={paths}
      fetcher={fetcher}
      home={home}
      providers={false}
      usernames={false}
      agentScopes={{ read: t('agents.read'), write: t('agents.write') }}
      onLanguage={onLanguage}
      page={AccountsLayout}
      picture={(u) => u.picture && `/api/social/people/${u.id}/picture?v=${u.picture}`}
    >
      {children}
    </AccountsProvider>
  )
}

/** Over the signed-out pages' card: the logo, back to the home page, and the language. */
function AuthHeader() {
  return (
    <div className="flex items-center justify-between gap-2">
      {/* A full page load: the home page is served by the server, not the app. */}
      <a href={import.meta.env.BASE_URL}>
        <Logo className="text-xl" />
      </a>
      <LanguageSwitcher />
    </div>
  )
}

/** What follows the session: the account's language, and once signed out, the API answers kept offline and the route being drawn go. */
function Session() {
  useAccountLanguage()
  const signedOut = useMe().data === null
  useEffect(() => {
    // The service worker keeps API answers for offline use; they were the last account's.
    if (!signedOut) return
    void globalThis.caches?.delete('api')
    usePlan.getState().reset()
  }, [signedOut])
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
      // A friend request answered is no longer a notification.
      onChange={() => Promise.all([['hikes'], ['notifications']].map((queryKey) => qc.invalidateQueries({ queryKey })))}
      fetcher={fetcher}
      displayName={displayName}
    >
      {children}
    </SocialProvider>
  )
}

/** The route planner, where the server has a router. */
function Planner() {
  const planner = useAuthState().data?.planner
  if (import.meta.env.MODE === 'demo') return <DemoPlan />
  return planner ? <PlanPage /> : <Navigate to="/" replace />
}

function ConnectAgentPage() {
  const me = useMe()
  if (me.isPending) return null
  return me.data ? <ConnectAgent /> : <SignInPage />
}

/** The sign-in, or what it waits for: the first admin's setup, the second step of a sign-in. */
function SignInPage() {
  const state = useAuthState().data
  if (state?.setupRequired) return <Setup />
  if (state?.mfa?.length) return <SecondStep methods={state.mfa} />
  return <SignIn />
}

function RequireAuth({ children }: { children: ReactNode }) {
  const me = useMe()
  if (me.isPending) return null
  if (!me.data) return <Navigate to="/login" replace />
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
