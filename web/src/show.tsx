import { createRoot, type Root } from 'react-dom/client'
import type { ReactNode } from 'react'
import { RawIntlProvider } from 'react-intl'
import { english } from './i18n'
import './styles/fonts.css'
import './styles/tokens.css'
import './styles/base.css'
import './styles/parts.css'
import './styles/pages.css'

let root: Root | undefined

/** For tests: puts this on an empty page. */
export function show(what: ReactNode) {
  root?.unmount()
  document.body.innerHTML = '<div></div>'
  root = createRoot(document.body.firstElementChild!)
  root.render(<RawIntlProvider value={english}>{what}</RawIntlProvider>)
}
