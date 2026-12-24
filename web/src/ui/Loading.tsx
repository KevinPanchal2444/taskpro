import { FormattedMessage } from 'react-intl'

/** Grey lines in the final places. The styles show them after 300 ms; most answers are there before. */
export const Loading = ({ rows = 3 }: { rows?: number }) => (
  <div className="grid animate-after-300ms gap-4 px-1 py-3" data-loading>
    <p className="sr-only">
      <FormattedMessage id="loading" />
    </p>
    {Array.from({ length: rows }, (_, at) => (
      <span key={at} className="h-[1rem] max-w-[30rem] rounded-[4px] bg-ink/9 nth-of-type-[even]:max-w-[22rem]" />
    ))}
  </div>
)
