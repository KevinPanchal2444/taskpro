import { JSDOM } from 'jsdom'
import { readFileSync } from 'node:fs'
import { renderToStaticMarkup } from 'react-dom/server'
import { expect, test } from 'vitest'
import { Reader } from './Reader'

const draw = (text: string) =>
  new JSDOM(
    renderToStaticMarkup(
      <Reader
        text={text}
        nameOf={id => (id === 'b0b' ? 'Bob Ray' : undefined)}
        taskLink={key => key.startsWith('OPS-') && <a href={`/t/${key}`}>{key}</a>}
        picture={(file, name) => <img src={`/files/${file}`} alt={name} />}
        fileLink={(file, text) => <a href={`/files/${file}`}>{text}</a>}
      />,
    ),
  ).window.document.body.firstElementChild!

const samples = readFileSync('../testdata/markdown/attacks.txt', 'utf8').split(/^=== /m).slice(1).map(s => ({ name: s.slice(0, s.indexOf('\n')), text: s.slice(s.indexOf('\n') + 1) }))

test.each(samples)('read without harm: $name', ({ text }) => {
  for (const element of draw(text).querySelectorAll('*')) {
    expect(['P', 'A', 'SPAN', 'PRE', 'CODE', 'DIV', 'TABLE', 'TBODY', 'TR', 'TH', 'TD', 'BR', 'STRONG', 'EM', 'S', 'UL', 'OL', 'LI', 'H3', 'H4', 'BLOCKQUOTE', 'HR']).toContain(element.tagName)
    for (const { name, value } of element.attributes) {
      expect(['href', 'target', 'rel', 'tabindex', 'data-table', 'data-mention', 'data-level', 'start', 'style', 'id', 'aria-labelledby']).toContain(name)
      if (name === 'href') expect(value).toMatch(/^((https?|mailto):|\/t\/OPS-)/i)
    }
  }
})

test('people, keys of tasks and addresses become what they stand for, but not in code', () => {
  const box = draw('Ask [@](user:b0b) or [@](user:gone) about OPS-12, not UTF-8. See https://example.com/a_(b), and `OPS-13 https://example.com`.')
  expect(box.textContent).toBe('Ask @Bob Ray or @? about OPS-12, not UTF-8. See https://example.com/a_(b, and OPS-13 https://example.com.'.replace('(b,', '(b),'))
  expect([...box.querySelectorAll('a')].map(a => a.getAttribute('href'))).toEqual(['/t/OPS-12', 'https://example.com/a_(b'])
})

test('pictures and files of the task, and nothing that only looks like one', () => {
  const id = '0198f3c1-7a52-7d10-9c1e-5b1f3d7a2f10'
  const box = draw(`![A lamp](file:${id}) and [the plan](file:${id}), [![small](file:${id})](https://example.com)`)
  expect([...box.querySelectorAll('img')].map(i => [i.getAttribute('src'), i.alt])).toEqual([[`/files/${id}`, 'A lamp']])
  expect([...box.querySelectorAll('a')].map(a => `${a.getAttribute('href')} ${a.textContent}`)).toEqual([`/files/${id} the plan`, 'https://example.com small'])
  const wrong = draw(`![a](file:../../auth/sign-out) [b](file:${id}/../x) ![c](https://example.com/c.png) [d](FILE:${id})`)
  expect(wrong.querySelectorAll('img, a')).toHaveLength(0)
  expect(wrong.textContent).toBe('a b c d')
})

test('a list of tasks, a table and headings below those of the page', () => {
  const box = draw('# One\n\n- [x] done\n- [ ] open\n\n| a | b |\n|---|--:|\n| 1 | 2 |')
  expect(box.querySelector('h3')!.dataset.level).toBe('1')
  expect([...box.querySelectorAll('input')].map(i => i.checked)).toEqual([true, false])
  expect(box.querySelectorAll('td')[1]!.style.textAlign).toBe('right')
})
