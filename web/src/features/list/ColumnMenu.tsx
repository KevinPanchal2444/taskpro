import type { ReactElement } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Menu, MenuTick } from '../../ui/Menu'
import type { ProjectBody } from '../../api/gen/types'
import { isExtra, useShown } from '../tasks'
import { columnsFor, factsOf, writeColumns, type Column } from './columns'

export function ColumnMenu({ shown, project, ...menu }: { shown: Column[]; project?: ProjectBody; trigger: ReactElement; isOpenAtFirst?: boolean }) {
  const { show } = useShown()
  const { formatMessage } = useIntl()
  const pick = (column: Column, isOn: boolean) => show({ columns: writeColumns(isOn ? [...shown, column] : shown.filter(c => c !== column)) })
  return (
    <Menu name={formatMessage({ id: 'list.columns' })} align="end" {...menu}>
      {columnsFor(project)
        .filter(c => c !== 'title')
        .map(c => (
          <MenuTick key={c} isOn={shown.includes(c)} onPick={isOn => pick(c, isOn)}>
            {isExtra(c) ? <span className="min-w-0 wrap-anywhere">{factsOf(c, project).extra?.name}</span> : <FormattedMessage id={`list.column.${c}`} />}
          </MenuTick>
        ))}
    </Menu>
  )
}
