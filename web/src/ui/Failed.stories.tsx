import { FormattedMessage } from 'react-intl'
import { Failed } from './Failed'

export default { title: 'Failed' }

export const WithNumber = () => (
  <Failed what="The people could not be loaded" id="0198f3c1-7a52-7d10-9c1e-5b1f3d7a2f10" onRetry={() => {}}>
    <FormattedMessage id="fault.busy" />
  </Failed>
)
export const WithoutNumber = () => (
  <Failed what="The people could not be loaded" onRetry={() => {}}>
    <FormattedMessage id="fault.no_answer" />
  </Failed>
)
