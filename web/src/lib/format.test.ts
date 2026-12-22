import { describe, expect, it } from 'vitest'

import { formatDuration, formatRelative } from './format'

describe('formatDuration', () => {
  it('rounds to the minute, into the next hour if need be', () => {
    expect(formatDuration(3 * 3600 - 10)).toBe('3h00')
    expect(formatDuration(3595)).toBe('1h00')
    expect(formatDuration(3700)).toBe('1h02')
    expect(formatDuration(600)).toBe('10 min')
  })
})

describe('formatRelative', () => {
  const now = Date.parse('2026-09-28T12:00:00Z')

  it('says just now under a minute', () => {
    expect(formatRelative('2026-09-28T11:59:30Z', now)).toBe('just now')
  })

  it('picks the largest whole unit', () => {
    expect(formatRelative('2026-09-28T11:55:00Z', now)).toMatch(/5 min/)
    expect(formatRelative('2026-09-26T12:00:00Z', now)).toMatch(/2 days ago/)
  })
})
