import { providerAccount } from '@/features/auth/api'
import { useConfig, useMe } from '@/features/auth/useAuth'

/**
 * kipitid's account page when kipitid signs the user in: their profile (name, language, visibility) is edited there,
 * for every app, and comes back through the sync. Undefined otherwise, or while the config loads.
 */
export function useKipitidAccount() {
  const config = useConfig().data
  const atProvider = useMe().data?.atProvider
  return config?.kipitid && config.oidc && atProvider ? providerAccount(config.oidc, config.oidcClientId) : undefined
}
