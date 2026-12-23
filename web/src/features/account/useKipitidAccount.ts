import { useAuthState } from '@/lib/auth'

/**
 * kipitid's account page when kipitid signs the user in: their name and language are edited there, for
 * every app, and come back through the sync. Undefined otherwise.
 */
export function useKipitidAccount() {
  const state = useAuthState().data
  return state?.atProvider ? state.account : undefined
}
