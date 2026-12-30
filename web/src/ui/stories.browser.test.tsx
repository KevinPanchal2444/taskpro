import { composeStories, type Meta } from '@storybook/react-vite'
import axe from 'axe-core'
import { afterEach, beforeEach, describe, expect, test } from 'vitest'
import { page } from 'vitest/browser'
import preview from '../../.storybook/preview'

type Story = { run: () => Promise<void>; parameters: { axeOff?: string[] } }
const files = import.meta.glob<Record<string, unknown> & { default: Meta }>('../**/*.stories.tsx', { eager: true })
const stories = Object.values(files).flatMap(file =>
  Object.keys(file)
    .filter(name => name !== 'default')
    .map(name => ({
      name: `${file.default.title}, ${name}`,
      of: (globals: object) => (composeStories(file as never, { ...preview, initialGlobals: globals }) as Record<string, Story>)[name]!,
    })),
)

test('every component has stories', () => {
  const parts = Object.keys(import.meta.glob(['./*.tsx', '!./*.stories.tsx', '!./*.test.tsx']))
  const withStories = Object.keys(files).map(file => file.replace('../ui/', './').replace('.stories', ''))
  const unseen = ['./Glide.tsx', './opens.tsx', './transfer.tsx']
  const inOthers = ['./Tooltip.tsx'] // Button, Focused
  expect(parts.filter(p => ![...withStories, ...unseen, ...inOthers].includes(p))).toEqual([])
})

/** Movements are taken to their end, because axe would measure the colours of something half visible. */
const settle = async () => {
  await new Promise(done => setTimeout(done, 50))
  for (const a of document.getAnimations()) if (a.effect?.getComputedTiming().iterations !== Infinity) a.finish()
}

describe.each(['light', 'dark'])('axe, %s', theme => {
  beforeEach(() => page.viewport(1280, 800))
  test.each(stories)('$name', async ({ of }) => {
    const story = of({ theme, language: 'english' })
    await story.run()
    await settle()
    expect(document.documentElement.dataset.theme).toBe(theme)
    const rules = Object.fromEntries((story.parameters.axeOff ?? []).map(rule => [rule, { enabled: false }]))
    const { violations, passes } = await axe.run(document, { rules, runOnly: ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'] })
    expect(violations.map(v => `${v.id}: ${v.nodes.map(n => `${n.html} ${n.failureSummary}`).join('\n')}`)).toEqual([])
    expect(passes.length).toBeGreaterThan(0)
  })
})

describe('words 40% longer on a screen of 320 px', () => {
  beforeEach(() => page.viewport(320, 640))
  afterEach(() => page.viewport(1280, 800))
  test.each(stories)('$name', async ({ of }) => {
    await of({ theme: 'light', language: 'long' }).run()
    await settle()
    const tooWide = [...document.body.querySelectorAll('*')].filter(
      e => e.getBoundingClientRect().right > 320.5 && !e.closest('.sr-only, nav > :first-child, [href="#main"]'),
    )
    expect(tooWide.map(e => e.outerHTML.slice(0, 200))).toEqual([])
  })
})
