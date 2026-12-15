import { describe, expect, it } from 'vitest'

import { safeNext } from './actions'

describe('safeNext', () => {
  it.each([
    ['/account', '/account'],
    ['/events/42?tab=seats', '/events/42?tab=seats'],
  ])('keeps the in-app path %s', (input, want) => {
    expect(safeNext(input)).toBe(want)
  })

  it.each([
    [null],
    [''],
    ['https://evil.example'],
    ['//evil.example'],
    ['/\\evil.example'],
    ['javascript:alert(1)'],
    ['account'],
  ])('rejects %s (open redirect) and goes home', (input) => {
    expect(safeNext(input)).toBe('/')
  })
})
