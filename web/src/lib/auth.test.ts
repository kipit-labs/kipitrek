import { describe, expect, it } from 'vitest'

import { movedLink } from './auth'

describe('movedLink', () => {
  it('moves the token of the reset and invite links emailed before into the hash', () => {
    expect(movedLink('/reset-password', '?token=a-b_c')).toBe('/reset-password#token=a-b_c')
    expect(movedLink('/reset-password', '?invite=1&token=x')).toBe('/reset-password#token=x')
  })

  it('sends an old email verification to sign in', () => {
    expect(movedLink('/verify', '?token=x')).toBe('/login')
  })

  it('leaves any other address', () => {
    expect(movedLink('/reset-password', '')).toBeNull()
    expect(movedLink('/reset-password', '?invite=1')).toBeNull()
    expect(movedLink('/hikes', '?token=x')).toBeNull()
  })
})
