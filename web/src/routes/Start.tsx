import { useIntl } from 'react-intl'
import { emptyClass } from '../ui/Empty'
import { stageClass } from '../ui/Missing'
import { usePageTitle } from '../ui/usePageTitle'

/** What a finished build shows at `/` until there is a sign-in. */
export function Start() {
  const { formatMessage } = useIntl()
  const title = formatMessage({ id: 'start.title' })
  usePageTitle(title)
  return (
    <div className={stageClass}>
      <div className={emptyClass}>
        <h1>{title}</h1>
        <p>{formatMessage({ id: 'start.text' })}</p>
      </div>
    </div>
  )
}
