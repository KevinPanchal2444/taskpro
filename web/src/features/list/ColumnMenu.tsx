import { useNavigate } from '@tanstack/react-router'
import type { ReactElement } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Menu, MenuTick } from '../../ui/Menu'
import { allColumns, writeColumns, type Column } from './columns'

export function ColumnMenu({ shown, ...menu }: { shown: Column[]; trigger: ReactElement; isOpenAtFirst?: boolean }) {
  const navigate = useNavigate()
  const { formatMessage } = useIntl()
  const pick = (column: Column, isOn: boolean) =>
    void navigate({ to: '.', search: old => ({ ...old, columns: writeColumns(isOn ? [...shown, column] : shown.filter(c => c !== column)) }), replace: true })
  return (
    <Menu name={formatMessage({ id: 'list.columns' })} align="end" {...menu}>
      {allColumns
        .filter(c => c !== 'title')
        .map(c => (
          <MenuTick key={c} isOn={shown.includes(c)} onPick={isOn => pick(c, isOn)}>
            <FormattedMessage id={`list.column.${c}`} />
          </MenuTick>
        ))}
    </Menu>
  )
}
