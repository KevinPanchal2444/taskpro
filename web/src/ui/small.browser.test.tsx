import { expect, test } from 'vitest'
import { show } from '../show'
import { Face } from './small'

test('the two letters for a person are whole signs', async () => {
  for (const [name, letters] of Object.entries({ 'ann lee ray': 'AL', '😀  Ann': '😀A', Bo: 'B' })) {
    show(<Face name={name} />)
    await expect.poll(() => document.querySelector('[data-letters]')?.getAttribute('data-letters')).toBe(letters)
  }
})

test('a picture that does not come leaves the two letters', async () => {
  show(<Face name="Ann Lee" picture="data:image/png;base64,broken" />)
  await expect.poll(() => document.querySelector('[data-letters]')?.getAttribute('data-letters')).toBe('AL')
  expect(document.querySelector('img')).toBeNull()
})
