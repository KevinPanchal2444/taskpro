import '../../i18n/lists'
import type { ReactElement } from 'react'
import { FormattedMessage } from 'react-intl'
import { Menu, MenuItem } from '../../ui/Menu'

type Props = { name: string; trigger: ReactElement; isOpenAtFirst?: boolean; onChange: () => void; onDelete: () => void }

export const ViewMenu = ({ onChange, onDelete, ...menu }: Props) => (
  <Menu align="end" {...menu}>
    <MenuItem icon="users-three" onPick={onChange}>
      <FormattedMessage id="view.change" />
    </MenuItem>
    <MenuItem icon="trash" danger onPick={onDelete}>
      <FormattedMessage id="view.delete" />
    </MenuItem>
  </Menu>
)
