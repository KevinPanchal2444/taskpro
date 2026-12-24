import { FormattedMessage } from 'react-intl'
import { entranceTextClass } from './Entrance'

/** Instead of a page that needs a mailed link. The secret part is gone after loading the page again, because it is kept nowhere. */
export const NoLink = () => (
  <p className={entranceTextClass}>
    <FormattedMessage id="link.none" />
  </p>
)
