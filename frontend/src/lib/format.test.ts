import { describe, expect, it } from 'vitest'

import { capitalize, formatCount, formatPaise } from './format'

describe('formatPaise', () => {
  it.each([
    [250000, '₹2,500'],
    [12345, '₹123.45'],
    [120050, '₹1,200.50'],
    [100, '₹1'],
    [1, '₹0.01'],
    [10000000, '₹1,00,000'],
    [1234567800, '₹1,23,45,678'],
    [0, '₹0'],
  ])('%i paise is %s', (paise, expected) => {
    expect(formatPaise(paise)).toBe(expected)
  })
})

describe('formatCount', () => {
  it('groups digits the Indian way', () => {
    expect(formatCount(20000)).toBe('20,000')
    expect(formatCount(1234567)).toBe('12,34,567')
  })
})

describe('capitalize', () => {
  it('upper-cases the first letter', () => {
    expect(capitalize('theatre')).toBe('Theatre')
    expect(capitalize('')).toBe('')
  })
})
