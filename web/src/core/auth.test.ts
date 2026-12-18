import {describe, expect, it} from 'vitest'
import {loginUrl} from './auth.ts'

describe('loginUrl', () => {
  it('returns to a same-origin path', () => {
    expect(loginUrl({next: '/docs/hero?v=1'})).toBe('/auth/login?next=%2Fdocs%2Fhero%3Fv%3D1')
  })
  it('drops next values the server would ignore anyway', () => {
    expect(loginUrl({next: '//evil.example'})).toBe('/auth/login')
    expect(loginUrl({next: 'https://evil.example'})).toBe('/auth/login')
  })
  it('asks for credentials again to switch accounts', () => {
    expect(loginUrl({next: '/search', prompt: 'login'})).toBe('/auth/login?next=%2Fsearch&prompt=login')
    expect(loginUrl()).toBe('/auth/login')
  })
})
