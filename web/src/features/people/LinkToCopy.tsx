import '../../i18n/people'
import { FormattedMessage, useIntl } from 'react-intl'
import { CopyField } from '../../ui/CopyField'

/** For a server that sends no mail. */
export function LinkToCopy({ address, link }: { address: string; link: string }) {
  const { formatMessage } = useIntl()
  return (
    <CopyField
      label={formatMessage({ id: 'invite.link' }, { address })}
      help={formatMessage({ id: 'invite.link.help' })}
      value={link}
      name={formatMessage({ id: 'invite.copy' }, { address })}
      copied={<FormattedMessage id="invite.copied" values={{ address }} />}
      notCopied={<FormattedMessage id="invite.not_copied" />}
    />
  )
}
