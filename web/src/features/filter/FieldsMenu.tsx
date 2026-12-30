import { useRef, type ReactElement } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Menu, MenuAction } from '../../ui/Menu'
import type { FieldName } from './fields'

type Props = { fields: FieldName[]; nameOf: (field: string) => string; onPick: (field: FieldName) => void; trigger: ReactElement; isOpenAtFirst?: boolean }

export function FieldsMenu({ fields, nameOf, onPick, ...menu }: Props) {
  const { formatMessage } = useIntl()
  const picked = useRef<FieldName>(undefined)
  return (
    <Menu
      name={formatMessage({ id: 'filter.add' })}
      // Not before the menu is gone, because it takes the focus with it.
      onClosed={() => {
        if (picked.current) onPick(picked.current)
        picked.current = undefined
      }}
      {...menu}
    >
      {fields.map(field => (
        <MenuAction key={field} onPick={() => void (picked.current = field)}>
          <FormattedMessage id={`filter.field.${field}`} defaultMessage={nameOf(field)} />
        </MenuAction>
      ))}
    </Menu>
  )
}
