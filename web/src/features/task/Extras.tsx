import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Button, IconButton } from '../../ui/Button'
import { ExtraMenu, extraName, ExtraShown, extrasOf, extraValue, type Change } from '../tasks'
import { factsClass, nameClass, valueClass, type Open } from './parts'

const shownFirst = 5

/** The extra fields of the project, below the others. Empty ones show only for those who may fill them. */
export function Extras({ workspace, project, task, words, mayEdit, onChange }: Omit<Open, 'isPage'> & { mayEdit: boolean; onChange: Change }) {
  const { formatMessage } = useIntl()
  const [isAll, setAll] = useState(false)
  const valueOf = (id: string) => extraValue(task, extraName(id))
  const all = extrasOf(project).filter(f => mayEdit || valueOf(f.id) !== null)
  if (!all.length) return null
  return (
    <>
      <dl className={factsClass}>
        {all.map((field, at) => {
          const value = valueOf(field.id)
          const shown = value !== null && <ExtraShown {...{ field, task, words }} />
          const isLink = field.kind === 'url' && value !== null
          const menu = { field, task, onChange, workspace: workspace.id }
          return (
            <div key={field.id} className={`col-span-2 grid grid-cols-subgrid ${value === null ? 'print:hidden' : ''} ${isAll || at < shownFirst ? '' : 'hidden print:grid'}`}>
              <dt className={`${nameClass} wrap-anywhere`}>{field.name}</dt>
              <dd className="m-0 flex min-h-control-list min-w-0 items-center gap-2 max-medium:min-h-[2.75rem]">
                {isLink ? (
                  <>
                    <a href={value as string} target="_blank" rel="noopener noreferrer" className="truncate">
                      {value as string}
                    </a>
                    {mayEdit && <ExtraMenu {...menu} trigger={<IconButton icon="dots-three" name={formatMessage({ id: 'task.extra.change' }, { field: field.name })} data-field={extraName(field.id)} />} />}
                  </>
                ) : mayEdit ? (
                  <ExtraMenu
                    {...menu}
                    trigger={
                      <button type="button" className={valueClass} data-field={extraName(field.id)}>
                        <span className="sr-only">{field.name}: </span>
                        {shown || (
                          <span className="text-muted">
                            <FormattedMessage id="task.extra.add" />
                          </span>
                        )}
                      </button>
                    }
                  />
                ) : (
                  shown
                )}
              </dd>
            </div>
          )
        })}
      </dl>
      {all.length > shownFirst && !isAll && (
        <div className={`${factsClass} print:hidden`}>
          <div className="col-start-2">
            <Button onClick={() => setAll(true)}>
              <FormattedMessage id="task.extra.all" values={{ count: all.length }} />
            </Button>
          </div>
        </div>
      )}
    </>
  )
}
