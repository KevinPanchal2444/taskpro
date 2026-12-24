import { expect, test } from 'vitest'
import en from './en.json'
import { long } from './long'
import notes from './notes.json'

test('every text has a note, and every note a text', () => {
  expect(Object.keys(notes)).toEqual(Object.keys(en))
  expect(Object.values(notes).filter(note => !note)).toEqual([])
})

test('the test language makes words longer and keeps what is filled in', () => {
  const { formatMessage } = long
  expect(formatMessage({ id: 'action.try_again' })).toBe('Tryöö againöö')
  expect(formatMessage({ id: 'fault.id' }, { id: 'abc' })).toBe('Requestööö abc')
  const wait = (seconds: number) => formatMessage({ id: 'fault.too_many_requests' }, { seconds, minutes: 0 })
  expect([wait(1), wait(30)]).toEqual([expect.stringContaining(' 1 secondööö,'), expect.stringContaining(' 30 secondsööö,')])
})
