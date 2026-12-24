import { FormattedMessage } from 'react-intl'
import { Bar } from './Bar'

export default { title: 'Bar' }

export const NoConnection = () => (
  <Bar>
    <FormattedMessage id="connection.lost" />
  </Bar>
)
