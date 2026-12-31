import { useQueryClient } from '@tanstack/react-query'
import { Popover } from 'radix-ui'
import { useEffect, useId, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import type { Condition, ProjectBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { Button, IconButton } from '../../ui/Button'
import { controlClass, Wrong } from '../../ui/fields'
import { menuClass } from '../../ui/menuLooks'
import { today } from '../tasks'
import { daysOf, factsOf, opsOf, withOp, type FieldName, type Op } from './fields'
import type { Choice, Wording } from './useWording'

type Props = {
  /** Its place among the conditions, which finds its button. */
  at: number
  condition: Condition
  wording: Wording
  workspace: string
  project?: ProjectBody
  onChange: (condition: Condition) => void
  onRemove: () => void
  onClose: () => void
}
type PartProps = { condition: Condition; onChange: (values: unknown[]) => void }

const labelClass = 'grid gap-1 font-[500]'

/** Opens below the button of a condition. Each change shows at once behind it. */
export function ConditionPanel({ at, condition, wording, workspace, project, onChange, onRemove, onClose }: Props) {
  const { op } = condition
  const field = condition.field as FieldName
  const facts = factsOf(field, project)
  const button = () => document.querySelector<HTMLElement>(`[data-condition="${at}"]`)
  // A text that waits for a pause is sent when the panel closes, but not after the condition is gone.
  const isRemoved = useRef(false)
  const set = (values: unknown[]) => !isRemoved.current && onChange({ ...condition, values })
  const kind = facts?.kind
  return (
    <Popover.Root open onOpenChange={isOpen => !isOpen && onClose()}>
      <Popover.Anchor asChild>
        <span className="pointer-events-none absolute inset-0" />
      </Popover.Anchor>
      <Popover.Portal>
        <Popover.Content
          className={`${menuClass} w-[19rem]`}
          aria-label={wording.nameOf(field)}
          align="start"
          sideOffset={6}
          collisionPadding={8}
          onInteractOutside={e => button()?.contains(e.target as Node) && e.preventDefault()} // which closes it itself
          onCloseAutoFocus={e => {
            e.preventDefault()
            const next = button() ?? document.querySelector<HTMLElement>('[data-add-filter]')
            next?.focus()
          }}
        >
          <div className="grid gap-3 p-2">
            {facts && (
              <label className={labelClass}>
                <FormattedMessage id="filter.how" />
                <select className={controlClass} value={op} onChange={e => onChange(withOp(condition, e.target.value as Op, facts))}>
                  {opsOf(facts).map(o => (
                    <option key={o} value={o}>
                      {wording.opName(field, o)}
                    </option>
                  ))}
                </select>
              </label>
            )}
            {op !== 'empty' && op !== 'not_empty' && facts && (
              <>
                {(kind === 'day' || kind === 'moment') && <Days condition={condition} dayOf={wording.dayOf} onChange={set} />}
                {kind === 'text' && (
                  <Written
                    label={<FormattedMessage id={field === 'text' ? 'filter.words' : 'filter.words.extra'} />}
                    value={condition.values?.[0]}
                    onWritten={text => set(text ? [text] : [])}
                  />
                )}
                {kind === 'number' && <Numbers key={daysOf(op)} condition={condition} onChange={set} />}
                {kind === 'task' && <Parents condition={condition} workspace={workspace} choices={wording.choicesOf(field)} onChange={set} />}
                {!/^(day|moment|text|number|tick|task)$/.test(kind!) && <Ticks condition={condition} name={wording.nameOf(field)} choices={wording.choicesOf(field)} onChange={set} />}
              </>
            )}
            <div>
              <Button
                icon="trash"
                onClick={() => {
                  isRemoved.current = true
                  onRemove()
                }}
              >
                <FormattedMessage id="filter.remove" />
              </Button>
            </div>
          </div>
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
  )
}

const manyChoices = 10

function Ticks({ condition: { values = [] }, name, choices, onChange }: PartProps & { name: string; choices: Choice[] }) {
  const [sought, setSought] = useState('')
  const found = choices.filter(c => c.name.toLocaleLowerCase().includes(sought.trim().toLocaleLowerCase()))
  // Without what does not exist any more, so that a broken condition can be repaired.
  const toggle = (value: Choice['value']) => onChange(choices.map(c => c.value).filter(v => (v === value ? !values.includes(v) : values.includes(v))))
  return (
    <fieldset className="m-0 grid min-w-0 gap-1 border-0 p-0">
      <legend className="sr-only">{name}</legend>
      {choices.length > manyChoices && (
        <label className={labelClass}>
          <FormattedMessage id="filter.find" />
          <input type="search" autoComplete="off" className={controlClass} value={sought} onChange={e => setSought(e.target.value)} />
        </label>
      )}
      <div className="max-h-[14rem] overflow-auto">
        {found.map(c => (
          <label key={c.value} className="flex min-h-[2.125rem] items-center gap-2 rounded-[7px] px-2 hover:bg-hover max-medium:min-h-[2.75rem]">
            <input type="checkbox" className="m-0 size-[1.125rem] shrink-0" checked={values.includes(c.value)} onChange={() => toggle(c.value)} />
            {c.look && <span aria-hidden="true">{c.look}</span>}
            <span className="min-w-0 wrap-anywhere">{c.name}</span>
          </label>
        ))}
      </div>
    </fieldset>
  )
}

const usualDays = ['today', 'today+1', 'today+7', 'today+30', 'today-1', 'today-7', 'today-30', 'week_start', 'month_start']

function Days({ condition: { op, values = [] }, dayOf, onChange }: PartProps & { dayOf: (value: unknown) => string }) {
  const label = (at: number) => (daysOf(op) === 1 ? 'filter.day' : at ? 'filter.day.until' : 'filter.day.from')
  return Array.from({ length: daysOf(op) }, (_, at) => {
    const value = String(values[at] ?? 'today')
    const isDate = /^\d/.test(value)
    const set = (day: string) => day && onChange(Array.from({ length: daysOf(op) }, (_, i) => (i === at ? day : (values[i] ?? 'today'))))
    return (
      <div key={at} className="grid gap-1">
        <label className={labelClass}>
          <FormattedMessage id={label(at)} />
          <select className={controlClass} value={isDate ? 'other' : value} onChange={e => set(e.target.value === 'other' ? today() : e.target.value)}>
            {[...new Set([...usualDays, ...(isDate ? [] : [value])])].map(day => (
              <option key={day} value={day}>
                {dayOf(day)}
              </option>
            ))}
            <option value="other">
              <FormattedMessage id="filter.day.other" />
            </option>
          </select>
        </label>
        {isDate && (
          <label className={labelClass}>
            <FormattedMessage id="filter.day.date" />
            <input type="date" max="9999-12-31" className={controlClass} value={value} onChange={e => set(e.target.value)} />
          </label>
        )}
      </div>
    )
  })
}

/** Asks the server when somebody pauses, and not with every letter. */
function Written({ label, value, isNumber, onWritten }: { label: ReactNode; value: unknown; isNumber?: boolean; onWritten: (text: string) => void }) {
  const [text, setText] = useState(String(value ?? ''))
  const waiting = useRef<{ timer?: ReturnType<typeof setTimeout>; send?: () => void }>({})
  const send = () => {
    clearTimeout(waiting.current.timer)
    waiting.current.send?.()
    waiting.current.send = undefined
  }
  useEffect(() => send, []) // what was typed just before closing
  const type = (text: string) => {
    setText(text)
    waiting.current.send = () => onWritten(text.trim())
    clearTimeout(waiting.current.timer)
    waiting.current.timer = setTimeout(send, 400)
  }
  return (
    <label className={labelClass}>
      {label}
      <input type={isNumber ? 'text' : 'search'} inputMode={isNumber ? 'decimal' : undefined} maxLength={200} autoComplete="off" className={controlClass} value={text} onChange={e => type(e.target.value)} onKeyDown={e => e.key === 'Enter' && send()} />
    </label>
  )
}

function Numbers({ condition: { op, values = [] }, onChange }: PartProps) {
  const known = useRef<unknown[]>([...values])
  return Array.from({ length: daysOf(op) }, (_, at) => (
    <Written
      key={at}
      isNumber
      label={<FormattedMessage id={daysOf(op) === 1 ? 'filter.number' : at ? 'filter.day.until' : 'filter.day.from'} />}
      value={values[at]}
      onWritten={text => {
        const number = text ? Number(text) : NaN
        known.current[at] = Number.isFinite(number) ? number : null // what is no number yet asks for nothing
        onChange(Array.from({ length: daysOf(op) }, (_, i) => known.current[i] ?? null))
      }}
    />
  ))
}

function Parents({ condition: { values = [] }, workspace, choices, onChange }: PartProps & { workspace: string; choices: Choice[] }) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const id = useId()
  const [key, setKey] = useState('')
  const [isMissing, setMissing] = useState(false)
  const add = async (e: FormEvent) => {
    e.preventDefault()
    try {
      const task = await client.fetchQuery(queries.taskByKey(workspace, key.trim().toUpperCase()))
      onChange([...values.filter(v => v !== task), task])
      setKey('')
    } catch {
      setMissing(true)
    }
  }
  return (
    <form className="grid gap-2" onSubmit={e => void add(e)}>
      {values.map(v => {
        const name = choices.find(c => c.value === v)?.name ?? '?'
        return (
          <div key={String(v)} className="flex items-center gap-2">
            <span className="min-w-0 flex-1 truncate" title={name}>
              {name}
            </span>
            <IconButton icon="x" name={formatMessage({ id: 'filter.task.remove' }, { name })} onClick={() => onChange(values.filter(other => other !== v))} />
          </div>
        )
      })}
      <label className={labelClass}>
        <FormattedMessage id="filter.task" />
        <input
          className={controlClass}
          autoComplete="off"
          value={key}
          aria-invalid={isMissing || undefined}
          aria-describedby={`${id}-wrong`}
          onChange={e => {
            setKey(e.target.value)
            setMissing(false)
          }}
        />
      </label>
      <div id={`${id}-wrong`} aria-live="polite" className="*:p-0">
        {isMissing && (
          <Wrong>
            <FormattedMessage id="filter.task.missing" />
          </Wrong>
        )}
      </div>
      <div>
        <Button type="submit">
          <FormattedMessage id="filter.task.add" />
        </Button>
      </div>
    </form>
  )
}
