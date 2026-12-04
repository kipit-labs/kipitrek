import { useAuthState } from '@/lib/auth'

/**
 * kipitid's account page when kipitid signs the user in: their profile (name, language, visibility) is edited there,
 * for every app, and comes back through the sync. Undefined otherwise.
 */
export function useKipitidAccount() {
  const state = useAuthState().data
  return state?.atProvider ? state.account : undefined
}
