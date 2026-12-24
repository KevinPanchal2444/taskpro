import { FormattedMessage } from 'react-intl'
import { complain, Messages, say } from './messages'

export default { title: 'Messages', component: Messages }

export const Short = { play: () => say('Invitation sent') }
export const WithUndo = { play: () => say('The invitation for mara@riverside.example is withdrawn', { name: 'Undo', run: () => {} }) }
export const Fault = { play: () => complain(<FormattedMessage id="fault.unsure" />) }
export const FaultAndMessage = {
  play: () => {
    complain(<FormattedMessage id="fault.busy" />)
    say('Invitation sent')
  },
}
