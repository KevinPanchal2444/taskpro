import { FormattedMessage } from 'react-intl'

/** Grey lines in the final places. The styles show them after 300 ms; most answers are there before. */
export const Loading = ({ rows = 3 }: { rows?: number }) => (
  <div className="loading">
    <p className="hidden-text">
      <FormattedMessage id="loading" />
    </p>
    {Array.from({ length: rows }, (_, at) => (
      <span key={at} />
    ))}
  </div>
)
