import type { Preview } from '@storybook/react-vite'
import { createMemoryHistory, createRootRoute, createRouter, RouterContextProvider } from '@tanstack/react-router'
import { RawIntlProvider } from 'react-intl'
import { english } from '../src/i18n'
import { long } from '../src/i18n/long'
import '../src/styles/fonts.css'
import '../src/styles/tokens.css'
import '../src/styles/base.css'
import '../src/styles/text.css'
import '../src/styles/theme.css'

// Links need a router to know their address. Nothing is loaded when one is pressed.
const router = createRouter({ routeTree: createRootRoute(), history: createMemoryHistory({ initialEntries: ['/w/depot'] }) })

const choice = (title: string, items: string[]) => ({ toolbar: { title, items, dynamicTitle: true } })

export default {
  initialGlobals: { theme: 'light', language: 'english' },
  globalTypes: { theme: choice('Theme', ['light', 'dark']), language: choice('Language', ['english', 'long']) },
  parameters: { layout: 'fullscreen', controls: { disable: true } },
  decorators: [
    (Story, { globals, parameters }) => {
      document.documentElement.dataset.theme = globals.theme
      return (
        <RawIntlProvider value={globals.language === 'long' ? long : english}>
          <RouterContextProvider router={router as never}>
            {parameters.page ? (
              <Story />
            ) : (
              <main className="relative h-dvh overflow-auto rounded-sheet bg-sheet p-6 ring ring-line outline-0 max-medium:rounded-none max-medium:ring-0 medium:@container/page">
                <Story />
              </main>
            )}
          </RouterContextProvider>
        </RawIntlProvider>
      )
    },
  ],
} satisfies Preview
