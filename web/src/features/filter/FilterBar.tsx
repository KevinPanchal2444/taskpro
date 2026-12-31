import { useQuery } from '@tanstack/react-query'
import { useId, useState, type ReactNode } from 'react'
import { FormattedMessage } from 'react-intl'
import type { Condition, ProjectBody, WorkspaceBody } from '../../api/gen/types'
import type { Asked } from '../../api/live/lists'
import { queries } from '../../api/queries'
import { RequestFault } from '../../api/request'
import { useDialog } from '../../api/useDialog'
import { Button, buttonLooks } from '../../ui/Button'
import { Wrong } from '../../ui/fields'
import { Icon } from '../../ui/Icon'
import { opens } from '../../ui/opens'
import { useShown, useWords } from '../tasks'
import { factsOf, fieldsFor, isComplete, newCondition } from './fields'
import { useWording } from './useWording'

const FieldsMenu = opens(() => import('./FieldsMenu').then(m => m.FieldsMenu))
const none: Condition[] = []

type Props = {
  workspace: WorkspaceBody
  /** Without one the tasks come from every project. */
  project?: ProjectBody
  /** What the page asks the server, with the conditions of the address first. */
  asked: Asked
  /** At the end of the line. */
  children?: ReactNode
}

/** The conditions that the address holds, each as a button that opens what one can choose. All of them must be true of a task. */
export function FilterBar({ workspace: { id: workspace }, project, asked, children }: Props) {
  const { filter = none } = useShown().shown
  const words = useWords(workspace)
  const { all, change, tidy } = useConditions(filter, project)
  const wording = useWording(workspace, project, words, all)
  const [open, setOpen] = useState<number>()
  const panel = useDialog(() => import('./ConditionPanel').then(m => m.ConditionPanel))
  const wrong = useWrong(workspace, asked, filter.length)
  const id = useId()

  const show = (at: number) => {
    setOpen(at)
    void panel.load()
  }
  const close = () => {
    setOpen(undefined)
    tidy()
  }
  return (
    <div className="flex flex-wrap items-center gap-2 px-4 pb-2" data-filter-bar>
      {all.map((c, at) => {
        const fault = wrong.get(filter.indexOf(c))
        const isBroken = !fault && wording.isBroken(c)
        const text = wording.textOf(c)
        return (
          <span key={at} className="relative flex max-w-full min-w-0">
            <button
              type="button"
              className={`${buttonLooks.set} aria-invalid:text-danger aria-invalid:inset-ring-danger`}
              aria-haspopup="dialog"
              aria-expanded={open === at}
              aria-describedby={fault ? `${id}-${at}` : isBroken ? `${id}-broken` : undefined}
              data-condition={at}
              data-wrong={fault || isBroken ? '' : undefined}
              onClick={() => (open === at ? close() : show(at))}
            >
              {(fault || isBroken) && <Icon name="warning" className="text-[1rem] text-danger" />}
              <span className="max-w-[20rem] min-w-0 truncate" title={text}>
                {text}
              </span>
            </button>
            {open === at &&
              panel.show({
                at,
                condition: c,
                wording,
                workspace,
                project,
                onChange: now => change(all.with(at, now)),
                onRemove: () => {
                  setOpen(undefined)
                  change(all.toSpliced(at, 1))
                },
                onClose: close,
              })}
          </span>
        )
      })}
      <FieldsMenu
        fields={fieldsFor(project)}
        nameOf={wording.nameOf}
        onPick={field => {
          change([...all, newCondition(field, factsOf(field, project)!)])
          show(all.length)
        }}
        trigger={
          <Button icon="plus" data-add-filter="">
            <FormattedMessage id="filter.add" />
          </Button>
        }
      />
      {all.length > 1 && (
        <Button onClick={() => change([])}>
          <FormattedMessage id="filter.clear" />
        </Button>
      )}
      {children}
      {all.some(wording.isBroken) && (
        <p id={`${id}-broken`} className="basis-full text-muted">
          <FormattedMessage id="filter.broken" />
        </p>
      )}
      {[...wrong].map(([at, message]) => (
        <div key={at} id={`${id}-${all.indexOf(filter[at]!)}`} className="basis-full *:p-0">
          <Wrong>
            <FormattedMessage id="filter.wrong" values={{ condition: wording.textOf(filter[at]!), reason: message }} />
          </Wrong>
        </div>
      ))}
    </div>
  )
}

/** Those of the address, and here also one that has no value yet. */
function useConditions(filter: Condition[], project?: ProjectBody) {
  const { show } = useShown()
  const isDone = (c: Condition) => isComplete(c, project)
  const [{ from, all }, set] = useState({ from: filter, all: filter })
  // The address changed: by this bar, or because somebody went back or followed a link.
  if (from !== filter) {
    const isOurs = JSON.stringify(all.filter(isDone)) === JSON.stringify(filter)
    set({ from: filter, all: isOurs ? putBack(all, filter, isDone) : filter })
  }
  const change = (now: Condition[]) => {
    set({ from, all: now })
    const complete = now.filter(isDone)
    show({ filter: complete.length ? complete : undefined })
  }
  const tidy = () => {
    const now = all.filter(isDone)
    if (filter.every(isDone)) set({ from, all: now })
    else change(now) // the address came with one that is not complete
  }
  return { all, change, tidy }
}

/** The same conditions, but as the objects of the address, so that one can be found in the other. */
function putBack(all: Condition[], filter: Condition[], isDone: (c: Condition) => boolean) {
  let at = 0
  return all.map(c => (isDone(c) ? filter[at++]! : c))
}

/** What the server finds wrong, by the place of the condition in the address. */
function useWrong(workspace: string, asked: Asked, count: number) {
  const { error } = useQuery({ ...queries.tasks(workspace, asked), enabled: false })
  const faults = error instanceof RequestFault ? error.fields : []
  return new Map(
    faults.flatMap(f => {
      const at = /filter\[(\d+)\]/.exec(f.field)?.[1]
      return at && Number(at) < count ? [[Number(at), f.message] as const] : []
    }),
  )
}
