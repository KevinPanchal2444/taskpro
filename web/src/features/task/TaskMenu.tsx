import '../../i18n/transfer'
import { useNavigate } from '@tanstack/react-router'
import type { ReactElement } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Menu, MenuItem, MenuLine } from '../../ui/Menu'
import type { Open } from './parts'
import { useRemove } from './useRemove'

type Props = Pick<Open, 'workspace' | 'task' | 'isPage'> & { mayDelete: boolean; onTransfer?: () => void; trigger: ReactElement; isOpenAtFirst?: boolean }

export function TaskMenu({ workspace: { id, slug }, task, isPage, mayDelete, onTransfer, ...menu }: Props) {
  const navigate = useNavigate()
  const remove = useRemove(id, task)
  return (
    <Menu name={useIntl().formatMessage({ id: 'task.more' })} align="end" {...menu}>
      {!isPage && (
        <MenuItem icon="arrows-out-cardinal" onPick={() => void navigate({ to: '/w/$slug/t/$key', params: { slug, key: task.key } })}>
          <FormattedMessage id="task.page" />
        </MenuItem>
      )}
      {onTransfer && (
        <MenuItem icon="folder-simple" onPick={onTransfer}>
          <FormattedMessage id="transfer.open" />
        </MenuItem>
      )}
      {(!isPage || onTransfer) && mayDelete && <MenuLine />}
      {mayDelete && (
        <MenuItem icon="trash" danger onPick={() => remove.mutate()}>
          <FormattedMessage id="task.delete" />
        </MenuItem>
      )}
    </Menu>
  )
}
