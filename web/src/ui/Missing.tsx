import { Link } from '@tanstack/react-router'
import { FormattedMessage } from 'react-intl'

/** The same for what does not exist and for what one may not see, so that nobody learns what exists. */
export const Missing = () => (
  <div className="stage">
    <div className="empty">
      <h1>
        <FormattedMessage id="missing.title" />
      </h1>
      <p>
        <FormattedMessage id="missing.text" />
      </p>
      <Link className="button" to="/">
        <FormattedMessage id="action.back_to_start" />
      </Link>
    </div>
  </div>
)
