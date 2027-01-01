import '../../i18n/people'
import { FormattedMessage, useIntl } from 'react-intl'
import { IconButton } from '../../ui/Button'
import { TextField } from '../../ui/fields'
import { complain, say } from '../../ui/messages'

/** For a server that sends no mail. */
export function LinkToCopy({ address, link }: { address: string; link: string }) {
  const { formatMessage } = useIntl()
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(link)
      say(<FormattedMessage id="invite.copied" values={{ address }} />)
    } catch {
      complain(<FormattedMessage id="invite.not_copied" />)
    }
  }
  return (
    <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-2">
      <TextField
        label={formatMessage({ id: 'invite.link' }, { address })}
        help={formatMessage({ id: 'invite.link.help' })}
        readOnly
        value={link}
        onFocus={e => {
          e.target.select()
          e.target.scrollIntoView({ block: 'nearest' }) // WebKit does not do it by itself any more once the text is marked
        }}
      />
      <IconButton icon="link-simple" name={formatMessage({ id: 'invite.copy' }, { address })} onClick={copy} />
    </div>
  )
}
