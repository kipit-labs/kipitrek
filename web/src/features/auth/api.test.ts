import { describe, expect, it } from 'vitest'

import { providerAccount } from './api'

describe('providerAccount', () => {
  it('is the account page under the issuer, with or without its trailing slash', () => {
    expect(providerAccount('https://id.example.com')).toBe('https://id.example.com/account')
    expect(providerAccount('https://id.example.com/')).toBe('https://id.example.com/account')
    expect(providerAccount('https://example.com/id')).toBe('https://example.com/id/account')
  })
})
