import { useQuery } from '@tanstack/react-query'
import type { Account, AuthState as AccountsState } from '@kipit-labs/accounts'
import type { AppTheme } from '@kipit-labs/kipitidy/app-theme'

import { api } from './api'

/** Who can see a user's profile and hikes. */
export type Visibility = 'private' | 'friends' | 'public'

/**
 * The account of the accounts module, with kipitrek's own setting; picture is the version of their picture (usePicture),
 * avatarId what their generated avatar is drawn from, instead of id.
 * visibilityFrom is whose choice visibility is: kipitid's, kept at the link, or picked here; kipitidVisibility is what
 * kipitid said last, once it did.
 */
export type User = Account & {
  visibility: Visibility
  kipitidVisibility?: Visibility
  visibilityFrom: 'kipitid' | 'link' | 'app'
  picture?: string
  avatarId?: string
}

/**
 * The accounts module's state, with kipitrek's: oidc is the provider's issuer, when there is one; kipitid that it is
 * kipitid (it keeps people, friends and profiles); account kipitid's account page, which links back here;
 * planner that routes can be drawn along paths; theme the look kipitid's admin has kipitrek take, unset for its own.
 */
export type AuthState = AccountsState<User> & { oidc?: string; kipitid?: true; account?: string; planner?: true; theme?: AppTheme }

/** The sign-in state; the accounts package reads the same query. */
export const authQuery = { queryKey: ['auth'], queryFn: () => api<AuthState>('/auth/state'), staleTime: Infinity } as const

export function useAuthState() {
  return useQuery(authQuery)
}

/** The signed-in user, null when signed out; pending until the state is known. */
export function useMe() {
  return useQuery({ ...authQuery, select: (s) => s.user ?? null })
}

/**
 * Where a link emailed before the accounts package opens now: a reset link (?token=, an old invite's too:
 * ?invite=1&token=) on the page reading its token after #; an email verification on sign-in, accounts sign in without
 * one now. null for any other address.
 */
export function movedLink(pathname: string, search: string): string | null {
  if (pathname === '/verify') return '/login'
  const token = new URLSearchParams(search).get('token')
  return pathname === '/reset-password' && token ? `/reset-password#token=${encodeURIComponent(token)}` : null
}
