import { expect, test } from 'vitest'
import type { ProjectItem } from '../../api/gen/types'
import { entriesOf } from './favourites'

const project = (id: string) => ({ id, name: `Project ${id}` }) as ProjectItem
const ids = (count: number) => Array.from({ length: count }, (_, i) => String.fromCharCode(97 + i))
const shown = (count: number, favourites: string[]) => entriesOf(ids(count).toReversed().map(project), favourites).map(p => p.id)

test('the navigation shows favourites first and ten projects at most, but every favourite', () => {
  expect(shown(3, [])).toEqual(['a', 'b', 'c'])
  expect(shown(3, ['c', 'gone'])).toEqual(['c', 'a', 'b'])
  expect(shown(14, ['n'])).toEqual(['n', ...ids(9)])
  expect(shown(14, ids(12))).toEqual(ids(12))
})
