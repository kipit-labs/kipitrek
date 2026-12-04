import { accountsNamespace } from '@kipit-labs/accounts'
import { describe, expect, it } from 'vitest'

import i18n from '@/i18n'

import { leaveI18n } from './LeaveWording'

describe('leaveI18n', () => {
  it('words the deletion as leaving kipitrek, in both languages', () => {
    const leave = leaveI18n(i18n)
    expect(leave.t('account.deleteAccount', { ns: accountsNamespace, lng: 'en' })).toBe('Leave kipitrek')
    expect(leave.t('account.deleteForever', { ns: accountsNamespace, lng: 'fr' })).toBe('Quitter kipitrek définitivement')
    // The rest is the package's.
    expect(leave.t('account.signOut', { ns: accountsNamespace, lng: 'en' })).toBe('Sign out')
  })

  it("leaves the app's own strings as they were", () => {
    leaveI18n(i18n)
    expect(i18n.t('account.deleteAccount', { ns: accountsNamespace, lng: 'en' })).toBe('Delete my account')
    expect(i18n.t('account.deleteForever', { ns: accountsNamespace, lng: 'en' })).toBe('Delete my account forever')
  })
})
