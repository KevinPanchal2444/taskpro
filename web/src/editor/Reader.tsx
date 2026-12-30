import type { JSONContent } from '@tiptap/core'
import { Fragment, memo, useId, useMemo, type ReactNode } from 'react'
import { fileIn } from '../api/files'
import { isTooMuch, toDocument } from './read'

export type Around = {
  /** The name of somebody who is mentioned. */
  nameOf: (person: string) => string | undefined
  /** The link for a key such as OPS-12, or nothing if it is none. */
  taskLink: (key: string) => ReactNode
  /** A picture of the task. */
  picture: (file: string, name: string) => ReactNode
  /** The link to a file of the task. */
  fileLink: (file: string, text: ReactNode) => ReactNode
}

/** Only these open something. Any other address stays in the text, but nobody can press it. */
const isOpened = (url: unknown): url is string => typeof url === 'string' && /^(https?|mailto):/i.test(url)

/** Addresses and keys that stand in a text without being marked as links. */
const found = /(https?:\/\/[^\s<>"]*[^\s<>"'.,:;!?)\]}])|\b([A-Z][A-Z0-9]{1,9}-\d{1,9})\b/

/** A stored text for reading. It is drawn from this fixed set of elements, so nothing that stands in it can run. */
export const Reader = memo(function Reader({ text, ...around }: Around & { text: string }) {
  const document = useMemo(() => (isTooMuch(text) ? undefined : toDocument(text)), [text])
  if (!document)
    return (
      <div data-text className="whitespace-pre-wrap">
        {text}
      </div>
    )
  return <div data-text>{blocks(document, around)}</div>
})

const blocks = (node: JSONContent, around: Around): ReactNode => node.content?.map((child, at) => <Block key={at} node={child} around={around} />)

function Block({ node, around }: { node: JSONContent; around: Around }): ReactNode {
  const { attrs = {} } = node
  const inside = () => blocks(node, around)
  switch (node.type) {
    case 'paragraph':
      return <p>{inline(node, around)}</p>
    case 'heading': {
      // Below the headings of the page. How large it is, says the level that was written.
      const Heading = `h${Math.min(6, Number(attrs.level) + 2)}` as 'h3'
      return <Heading data-level={attrs.level as number}>{inline(node, around)}</Heading>
    }
    case 'blockquote':
      return <blockquote>{inside()}</blockquote>
    case 'horizontalRule':
      return <hr />
    case 'codeBlock':
      return (
        // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- it scrolls, also with the keyboard
        <pre tabIndex={0}>
          <code>{node.content?.[0]?.text}</code>
        </pre>
      )
    case 'bulletList':
      return <ul>{inside()}</ul>
    case 'orderedList':
      return <ol start={attrs.start as number}>{inside()}</ol>
    case 'listItem':
      return attrs.checked == null ? (
        <li>{inside()}</li>
      ) : (
        <Ticked isOn={attrs.checked as boolean}>{inside()}</Ticked>
      )
    case 'table':
      return (
        // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- as above
        <div data-table tabIndex={0}>
          <table>
            <tbody>
              {node.content?.map((row, r) => (
                <tr key={r}>
                  {row.content?.map((cell, c) => {
                    const Cell = cell.type === 'tableHeader' ? 'th' : 'td'
                    return (
                      <Cell key={c} style={{ textAlign: (cell.attrs?.align as 'left' | null) ?? undefined }}>
                        {inline(cell.content?.[0], around)}
                      </Cell>
                    )
                  })}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )
  }
}

function Ticked({ isOn, children }: { isOn: boolean; children: ReactNode }) {
  const id = useId()
  return (
    <li data-task>
      <input type="checkbox" checked={isOn} disabled readOnly aria-labelledby={id} />
      <div id={id}>{children}</div>
    </li>
  )
}

const inline = (node: JSONContent | undefined, around: Around): ReactNode => node?.content?.map((piece, at) => <Fragment key={at}>{marked(piece, around)}</Fragment>)

function marked({ type, text = '', attrs = {}, marks = [] }: JSONContent, around: Around): ReactNode {
  const isPlain = !marks.some(m => m.type === 'link' || m.type === 'code')
  let drawn: ReactNode
  if (type === 'hardBreak') drawn = <br />
  else if (type === 'mention') drawn = <span data-mention>@{around.nameOf(attrs.user as string) ?? '?'}</span>
  // Pictures from other servers would tell those servers who reads the text.
  else if (type === 'image') {
    const file = isPlain && fileIn(attrs.src)
    drawn = file ? around.picture(file, attrs.alt as string) : ((attrs.alt || attrs.src) as string)
  }
  else drawn = isPlain ? withLinks(text, around) : text
  for (const mark of marks.toReversed()) {
    if (mark.type === 'bold') drawn = <strong>{drawn}</strong>
    else if (mark.type === 'italic') drawn = <em>{drawn}</em>
    else if (mark.type === 'strike') drawn = <s>{drawn}</s>
    else if (mark.type === 'code') drawn = <code>{drawn}</code>
    else if (mark.type === 'link' && isOpened(mark.attrs?.href)) drawn = <Out to={mark.attrs.href}>{drawn}</Out>
    else if (mark.type === 'link' && fileIn(mark.attrs?.href)) drawn = around.fileLink(fileIn(mark.attrs?.href)!, drawn)
  }
  return drawn
}

const Out = ({ to, children }: { to: string; children: ReactNode }) => (
  <a href={to} target="_blank" rel="noopener noreferrer">
    {children}
  </a>
)

function withLinks(text: string, around: Around): ReactNode {
  const pieces = text.split(found) // text, address or nothing, key or nothing, text …
  if (pieces.length === 1) return text
  return pieces.map((piece, at) => {
    if (!piece) return null
    const kind = at % 3
    return <Fragment key={at}>{kind === 1 ? <Out to={piece}>{piece}</Out> : kind === 2 ? around.taskLink(piece) || piece : piece}</Fragment>
  })
}
