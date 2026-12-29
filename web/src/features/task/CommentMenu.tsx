import type { ReactElement } from 'react'
import { FormattedMessage } from 'react-intl'
import { Menu, MenuItem } from '../../ui/Menu'

type Props = { name: string; trigger: ReactElement; isOpenAtFirst?: boolean; onEdit?: () => void; onDelete: () => void }

export const CommentMenu = ({ onEdit, onDelete, ...menu }: Props) => (
  <Menu align="end" {...menu}>
    {onEdit && (
      <MenuItem icon="chat-circle" onPick={onEdit}>
        <FormattedMessage id="comment.edit" />
      </MenuItem>
    )}
    <MenuItem icon="trash" danger onPick={onDelete}>
      <FormattedMessage id="comment.delete" />
    </MenuItem>
  </Menu>
)
