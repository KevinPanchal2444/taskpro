import { parse, TYPE, type MessageFormatElement } from '@formatjs/icu-messageformat-parser'
import { createIntl } from 'react-intl'
import en from './en.json'

const lengthen = (parts: MessageFormatElement[]): MessageFormatElement[] =>
  parts.map(part => {
    if (part.type === TYPE.literal) return { ...part, value: part.value.replace(/\p{L}+/gu, word => word + 'ö'.repeat(Math.ceil(word.length * 0.4))) }
    if (part.type === TYPE.tag) return { ...part, children: lengthen(part.children) }
    if (part.type !== TYPE.plural && part.type !== TYPE.select) return part
    const options = Object.entries(part.options).map(([name, option]) => [name, { ...option, value: lengthen(option.value) }])
    return { ...part, options: Object.fromEntries(options) }
  })

/** The test language: every word is 40% longer, because German and Finnish need that room. A word without ö is written by hand. */
export const long = createIntl({
  locale: 'en-GB',
  messages: Object.fromEntries(Object.entries(en).map(([id, text]) => [id, lengthen(parse(text))])) as Record<keyof typeof en, MessageFormatElement[]>,
})
