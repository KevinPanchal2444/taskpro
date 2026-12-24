import { useEffect } from 'react'
import { useIntl } from 'react-intl'

/** The name of the window or tab. Every page has one heading, and whoever draws it calls this. */
export function usePageTitle(page: string) {
  const { formatMessage } = useIntl()
  const title = formatMessage({ id: 'page.title' }, { page })
  useEffect(() => {
    document.title = title
  }, [title])
}
