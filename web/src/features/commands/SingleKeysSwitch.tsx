import { FormattedMessage } from 'react-intl'
import { TickBox } from '../../ui/fields'
import { singleKeys, switchSingleKeys } from '../../ui/singleKeys'

export function SingleKeysSwitch() {
  const isOn = singleKeys.use()
  return <TickBox label={<FormattedMessage id="keys.single" />} help={<FormattedMessage id="keys.single.help" />} checked={isOn} onChange={e => switchSingleKeys(e.target.checked)} />
}
