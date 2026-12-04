import { accountsNamespace } from '@kipit-labs/accounts'
import type { i18n as I18n } from 'i18next'
import { useMemo, type ReactNode } from 'react'
import { I18nextProvider, useTranslation } from 'react-i18next'

import en from '@/locales/en.json'
import fr from '@/locales/fr.json'

/** A copy of i18n where the accounts package's deletion says leaving kipitrek; i18n itself keeps its strings. */
export function leaveI18n(i18n: I18n): I18n {
  const leave = i18n.cloneInstance({ forkResourceStore: true, lng: i18n.language })
  for (const [lng, catalog] of Object.entries({ en, fr })) {
    const account = leave.getResourceBundle(lng, accountsNamespace).account
    // Not a deep merge: the fork copies one level only, a deep one would write into i18n's own strings.
    leave.addResourceBundle(lng, accountsNamespace, { account: { ...account, ...catalog.accountsLeave.account } })
  }
  return leave
}

/**
 * Connected to kipitid, deleting an account it signs in only leaves kipitrek: the account stays at kipitid, with its
 * friends. The package's deletion (children) has one wording, so it gets this copy of i18n.
 * shortcut: a second i18n instance; drop it once @kipit-labs/accounts lets DeleteAccount take its wording.
 */
export function LeaveWording({ children }: { children: ReactNode }) {
  const { i18n } = useTranslation()
  // eslint-disable-next-line react-hooks/exhaustive-deps -- a copy per language: it doesn't follow i18n's switches
  const leave = useMemo(() => leaveI18n(i18n), [i18n, i18n.language])
  return <I18nextProvider i18n={leave}>{children}</I18nextProvider>
}
