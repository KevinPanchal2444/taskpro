import { readFileSync } from 'node:fs'
import { expect, test } from 'vitest'
import { file, makeTypes } from './makeTypes'

test('the types are those of api/openapi.json; `go run ./tools/dev gen` makes them again', () => {
  expect(readFileSync(file, 'utf8').replaceAll('\r\n', '\n')).toBe(makeTypes())
})
