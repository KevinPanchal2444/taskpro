import { Link } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { buttonLooks } from './Button'
import { emptyClass } from './Empty'
import { usePageTitle } from './usePageTitle'

/** Something in the middle of the page. */
export const stageClass = 'grid min-h-full place-items-center overflow-auto rounded-none bg-ground p-6 max-medium:p-0'

/** The same for what does not exist and for what one may not see, so that nobody learns what exists. */
export function Missing() {
  const title = useIntl().formatMessage({ id: 'missing.title' })
  usePageTitle(title)
  return (
    <div className={stageClass}>
      <MissingText title={<h1>{title}</h1>} />
    </div>
  )
}

/** The same inside a page, which has its heading already. */
export const MissingPart = () => (
  <MissingText
    title={
      <h2>
        <FormattedMessage id="missing.title" />
      </h2>
    }
  />
)

const MissingText = ({ title }: { title: ReactNode }) => (
  <div className={emptyClass}>
    {title}
    <p>
      <FormattedMessage id="missing.text" />
    </p>
    <Link className={buttonLooks.normal} to="/">
      <FormattedMessage id="action.back_to_start" />
    </Link>
  </div>
)
