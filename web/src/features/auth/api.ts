import { currentLanguage, type Language } from '@/i18n'
import { api, ApiError } from '@/lib/api'

/** Who can see a user's profile and hikes. */
export type Visibility = 'private' | 'friends' | 'public'

export type User = {
  id: string
  email: string
  /** Empty when the user has not set a display name. */
  name: string
  visibility: Visibility
  /** Empty until the user picks one; then it follows them across devices. */
  language: Language | ''
  /** Can open the admin panel. */
  isAdmin: boolean
  /** The account signs in at the provider (kipitid), which keeps its password. */
  atProvider?: boolean
  createdAt: string
}

/** How the instance is set up, as anyone may see it. */
export type AppConfig = {
  /** Mirrors REGISTRATION_ENABLED on the server. */
  registrationEnabled: boolean
  /** Whether the sign-up form accepts accounts; also true before the first account exists. */
  registrationOpen: boolean
  /**
   * False without a mail server: nothing is emailed, accounts sign in without
   * verifying their email, and admins hand out password links.
   */
  emailEnabled: boolean
  /** The issuer URL of the provider (kipitid) to sign in at, when there is one. */
  oidc?: string
  /** The app's client at the provider: kipitid's account page, opened from it, links back here. */
  oidcClientId?: string
  /** Whether passwords sign in; false when the provider is the only way in. */
  localLogin: boolean
  /** The provider is kipitid: it keeps people, friends and profiles, and deleting an account here leaves kipitrek. */
  kipitid?: boolean
}

/** Where to start signing in at the provider; next is the page to land on, prompt=login asks it to check again. */
export function providerSignIn(next = '/', fresh = false) {
  return `/api/auth/oidc/start?next=${encodeURIComponent(next)}${fresh ? '&prompt=login' : ''}`
}

/** The provider's host, as the page names it. */
export function providerHost(issuer: string) {
  return new URL(issuer).host
}

/**
 * kipitid's account page, under its issuer: where its accounts edit their profile, password and passkeys. Opened from
 * clientId, it links back to the app.
 */
export function providerAccount(issuer: string, clientId?: string) {
  const url = new URL('account', issuer.endsWith('/') ? issuer : `${issuer}/`)
  if (clientId) url.searchParams.set('from', clientId)
  return url.href
}

/** The provider's sign-in waiting in this browser to be linked to the account with email. */
export function fetchPendingLink() {
  return api<{ email: string }>('/auth/oidc/link')
}

/** Links the waiting sign-in to the account made here, given its password, and signs in. */
export function linkAccount(password: string) {
  return api<void>('/auth/oidc/link', { method: 'POST', body: JSON.stringify({ password }) })
}

/** Drops the waiting sign-in: nothing is linked. */
export function cancelLink() {
  return api<void>('/auth/oidc/link', { method: 'DELETE' })
}

export function fetchConfig() {
  return api<AppConfig>('/config')
}

export type Credentials = {
  email: string
  password: string
}

export async function fetchMe(): Promise<User | null> {
  try {
    return await api<User>('/auth/me')
  } catch (err) {
    if (err instanceof ApiError && err.status === 401) return null
    throw err
  }
}

export function login(credentials: Credentials) {
  return api<void>('/auth/login', { method: 'POST', body: JSON.stringify(credentials) })
}

/**
 * Creates an unverified account; it can sign in once the emailed link is followed.
 * Signing in while unverified answers 403 and emails a new link if the last one expired.
 */
export function register(credentials: Credentials) {
  // The verification email, and the account, use the language picked here.
  const body = { ...credentials, language: currentLanguage() }
  return api<User>('/auth/register', { method: 'POST', body: JSON.stringify(body) })
}

/** Consumes the token from the verification link and starts a session. */
export function verifyEmail(token: string) {
  return api<void>('/auth/verify', { method: 'POST', body: JSON.stringify({ token }) })
}

/** Emails a reset link. Succeeds whether or not the email has an account. */
export function requestPasswordReset(email: string) {
  return api<void>('/auth/password/forgot', { method: 'POST', body: JSON.stringify({ email }) })
}

/** Consumes the token from the reset link, sets the password and starts a session. */
export function resetPassword(input: { token: string; password: string }) {
  return api<void>('/auth/password/reset', { method: 'POST', body: JSON.stringify(input) })
}

/** Signs out every other session; this one keeps going. */
export function changePassword(input: { currentPassword: string; password: string }) {
  return api<void>('/auth/password', { method: 'POST', body: JSON.stringify(input) })
}

/**
 * Permanently deletes the account and everything tied to it, then signs out. An account at the provider sends no
 * password: a fresh sign-in there confirms instead.
 */
export function deleteAccount(password: string) {
  return api<void>('/me', { method: 'DELETE', body: JSON.stringify({ password }) })
}

/** redirect is the provider's sign-out, for a session signed in there: the browser goes on there. */
export function logout() {
  return api<{ redirect: string } | undefined>('/auth/logout', { method: 'POST' })
}
