import './api/link' // first, before the router reads the address
import { QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider } from '@tanstack/react-router'
import { StrictMode, useEffect } from 'react'
import { createRoot } from 'react-dom/client'
import { RawIntlProvider } from 'react-intl'
import { leaving } from './api/ask'
import { createClient } from './api/client'
import { dropOldDrafts } from './features/task/drafts'
import { english } from './i18n'
import { router } from './routes'
import { SignOut } from './routes/SignOut'
import { useKeptFocus } from './ui/useKeptFocus'
import './styles/fonts.css'
import './styles/tokens.css'
import './styles/base.css'
import './styles/text.css'
import './styles/theme.css'

// "Back" can show a page as it was, with the data of somebody who has signed out since.
addEventListener('pageshow', e => {
  if (!e.persisted) return
  document.documentElement.hidden = true
  location.reload()
})
dropOldDrafts()

// Radix stops the page below a dialog from scrolling with a style of its own, and looks here for the value that lets it.
Object.assign(globalThis, { __webpack_nonce__: document.querySelector<HTMLMetaElement>('meta[name=style-nonce]')?.nonce })

const client = createClient()

function App() {
  const isLeaving = !!leaving.use()
  useKeptFocus()
  useEffect(() => {
    if (isLeaving) client.clear()
  }, [isLeaving])
  if (isLeaving) return <SignOut />
  return (
    <QueryClientProvider client={client}>
      <RouterProvider router={router} context={{ client }} />
    </QueryClientProvider>
  )
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <RawIntlProvider value={english}>
      <App />
    </RawIntlProvider>
  </StrictMode>,
)
