import './api/link' // first, before the router reads the address
import { QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider } from '@tanstack/react-router'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { RawIntlProvider } from 'react-intl'
import { createClient } from './api/client'
import { english } from './i18n'
import { router } from './routes'
import './styles/fonts.css'
import './styles/tokens.css'
import './styles/base.css'
import './styles/theme.css'

// "Back" can show a page as it was, with the data of somebody who has signed out since.
addEventListener('pageshow', e => e.persisted && location.reload())

const client = createClient()
createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <RawIntlProvider value={english}>
      <QueryClientProvider client={client}>
        <RouterProvider router={router} context={{ client }} />
      </QueryClientProvider>
    </RawIntlProvider>
  </StrictMode>,
)
