import { FormattedMessage } from 'react-intl'
import { complain } from './messages'

export const hasFiles = (transfer: DataTransfer | null) => !!transfer?.types.includes('Files')

/**
 * The files that somebody pastes or drops. Word and Excel send a picture along with the text that was copied there; then the
 * text counts.
 */
export function filesFrom(transfer: DataTransfer | null): File[] {
  if (!transfer || !hasFiles(transfer) || (transfer.types.includes('text/html') && transfer.getData('text/plain').trim())) return []
  const all = [...transfer.items].filter(i => i.kind === 'file')
  const files = all.filter(i => !i.webkitGetAsEntry?.()?.isDirectory).flatMap(i => i.getAsFile() ?? [])
  if (files.length < all.length) complain(<FormattedMessage id="fault.folder" />)
  return files
}
