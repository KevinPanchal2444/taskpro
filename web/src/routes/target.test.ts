import { expect, test, vi } from 'vitest'
import { safeTarget } from './target'

test.each([
  ['/account/profile', '/account/profile'],
  ['/w/depot/settings/people?role=admin#tom', '/w/depot/settings/people?role=admin#tom'],
  ['/a/../w/depot', '/w/depot'],
  ['/w/x?to=//evil.example', '/w/x?to=//evil.example'],
  ['', '/'],
  [undefined, '/'],
  [['/account'], '/'],
  ['account', '/'],
  ['//evil.example', '/'],
  ['///evil.example', '/'],
  ['/\\evil.example', '/'],
  ['\\\\evil.example', '/'],
  ['/\t/evil.example', '/'],
  ['/\n/evil.example', '/'],
  ['/w\u0000', '/'],
  ['/w\u0085', '/'],
  [' //evil.example', '/'],
  ['/.//evil.example', '/'],
  ['/w/..//evil.example', '/'],
  ['https:evil.example', '/'],
  ['https://evil.example/w', '/'],
  ['https://tasks.example.com/w', '/'],
  ['javascript:alert(1)', '/'],
  ['data:text/html,x', '/'],
])('after signing in, %j leads to %s', (wanted, target) => {
  vi.stubGlobal('location', { origin: 'https://tasks.example.com' })
  expect(safeTarget(wanted)).toBe(target)
})
