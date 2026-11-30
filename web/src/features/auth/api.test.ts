import { describe, expect, it } from 'vitest'

import { providerAccount } from './api'

describe('providerAccount', () => {
  it('is the account page under the issuer, with or without its trailing slash', () => {
    expect(providerAccount('https://id.example.com')).toBe('https://id.example.com/account')
    expect(providerAccount('https://id.example.com/')).toBe('https://id.example.com/account')
    expect(providerAccount('https://example.com/id')).toBe('https://example.com/id/account')
  })

  it('says which app opened it, for kipitid to link back', () => {
    expect(providerAccount('https://id.example.com', 'kipitrek')).toBe('https://id.example.com/account?from=kipitrek')
    expect(providerAccount('https://id.example.com/', 'a b&c')).toBe('https://id.example.com/account?from=a+b%26c')
  })
})
