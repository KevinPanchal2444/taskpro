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
import './styles/parts.css'
import './styles/pages.css'
import './styles/narrow.css'

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <RawIntlProvider value={english}>
      <QueryClientProvider client={createClient()}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </RawIntlProvider>
  </StrictMode>,
)
