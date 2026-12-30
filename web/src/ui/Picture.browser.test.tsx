import { expect, test } from 'vitest'
import { showPicture } from './Picture'

const dot = 'data:image/gif;base64,R0lGODlhAQABAAAAACH5BAEKAAEALAAAAAABAAEAAAICTAEAOw=='

test('a small picture that is not there yet is asked for again, and meanwhile nothing looks broken', async () => {
  const asked: string[] = []
  const image = document.createElement('img')
  const src = Object.getOwnPropertyDescriptor(HTMLImageElement.prototype, 'src')!
  // The first time there is none, as from the server.
  Object.defineProperty(image, 'src', { get: src.get, set: (to: string) => src.set!.call(image, asked.push(to) === 1 ? 'data:image/png,no' : dot) })
  const stop = showPicture(image, '/small')
  await expect.poll(() => image.hasAttribute('src')).toBe(false)
  await expect.poll(() => image.naturalWidth, { timeout: 4_000 }).toBe(1)
  expect(asked).toEqual(['/small', '/small?again=1'])
  stop()
})
