import { createIntl } from 'react-intl'
import en from './en.json'

declare global {
  // eslint-disable-next-line @typescript-eslint/no-namespace -- the library looks for the known names of texts here
  namespace FormatjsIntl {
    interface Message {
      ids: keyof typeof en
    }
  }
}

/** Every text of the web app. What it is for stands in notes.json, for whoever translates it. */
export const english = createIntl({
  locale: 'en-GB',
  messages: en,
  // Whoever sees the page sees the name of the text then. The tests in a browser end with it.
  onError: reportError,
})
