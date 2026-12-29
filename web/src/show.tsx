import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import { createRoot, type Root } from 'react-dom/client'
import type { ReactNode } from 'react'
import { RawIntlProvider } from 'react-intl'
import { english } from './i18n'
import './styles/fonts.css'
import './styles/tokens.css'
import './styles/base.css'
import './styles/text.css'
import './styles/theme.css'

let root: Root | undefined

/** For tests: puts this at an address, for what has links or asks where it is. */
export function showAt(address: string, What: () => ReactNode) {
  const history = createMemoryHistory({ initialEntries: [address] })
  const router = createRouter({ history, routeTree: createRootRoute({ component: What, notFoundComponent: What }) })
  show(<RouterProvider router={router as never} />)
  return history
}

/** For tests: puts this on an empty page. */
export function show(what: ReactNode) {
  root?.unmount()
  document.body.innerHTML = '<div></div>'
  root = createRoot(document.body.firstElementChild!)
  root.render(<RawIntlProvider value={english}>{what}</RawIntlProvider>)
}
