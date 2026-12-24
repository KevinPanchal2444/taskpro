import { useRef, useState, type FormEvent, type KeyboardEvent } from 'react'
import { createTask, me, projects, type StatusId, type Task } from '../../demo/tasks'
import { buttonLooks } from '../../ui/Button'
import { Dialog, endsClass } from '../../ui/Dialog'
import { wrongClass } from '../../ui/fields'
import { Icon } from '../../ui/Icon'
import { ChoiceMenu } from '../../ui/Menu'
import { say } from '../../ui/messages'
import { Face } from '../../ui/small'
import { createStore } from '../../ui/store'
import { HeadButton } from '../navigation'
import { dueText } from './dates'
import { Down, dueChoices, personChoices, Status, statusChoices } from './fields'
import { useOpenTask } from './useOpenTask'

type Draft = Pick<Task, 'title' | 'status' | 'assignee' | 'due'> & { project: string }
const empty: Draft = { title: '', status: 'todo', assignee: me, due: null, project: 'OPS' }

// Closing the dialog keeps what was typed.
const draft = createStore({ open: false, ...empty })

export function openNewTask(start: { project?: string; status?: StatusId } = {}) {
  draft.set(old => ({ ...(old.title ? old : empty), ...start, open: true }))
}

export const NewTaskButton = ({ project }: { project?: string }) => (
  <HeadButton icon="plus" onClick={() => openNewTask({ project })}>
    New task
  </HeadButton>
)

export function NewTask() {
  const { open, project = 'OPS', ...fields } = draft.use()
  const [missing, setMissing] = useState(false)
  const title = useRef<HTMLInputElement>(null)
  const { show } = useOpenTask()
  const set = (change: Partial<Draft>) => draft.set(old => ({ ...old, ...change }))
  const close = () => {
    setMissing(false)
    draft.set(old => ({ ...old, open: false }))
  }
  const create = (e?: FormEvent) => {
    e?.preventDefault()
    if (!fields.title.trim()) {
      setMissing(true)
      return title.current?.focus()
    }
    const key = createTask(project, { ...fields, title: fields.title.trim() })
    set({ title: '' })
    close()
    say(`Created ${key}`, { name: 'Open', run: () => show(key) })
  }
  return (
    <Dialog title="New task" open={open} onClose={close} wide>
      {/* eslint-disable-next-line jsx-a11y/no-noninteractive-element-interactions -- Ctrl+Enter sends from every field */}
      <form onSubmit={create} onKeyDown={(e: KeyboardEvent) => e.key === 'Enter' && e.ctrlKey && create()}>
        <input
          ref={title}
          className="w-full border-0 bg-transparent px-2 pt-3 pb-6 text-heading font-[620] tracking-[-0.014em] outline-0"
          aria-label="Title"
          aria-invalid={missing || undefined}
          aria-describedby={missing ? 'title-missing' : undefined}
          placeholder="What is to be done?"
          autoComplete="off"
          value={fields.title}
          onChange={e => {
            setMissing(false)
            set({ title: e.target.value })
          }}
        />
        {missing && (
          <p className={wrongClass} id="title-missing" role="alert">
            <Icon name="warning" />
            Write what is to be done, then create the task.
          </p>
        )}
        <div className="flex flex-wrap gap-2">
          <ChoiceMenu
            name="Project"
            choices={Object.entries(projects).map(([value, text]) => ({ value, text }))}
            chosen={project}
            onPick={value => set({ project: value })}
            trigger={
              <button type="button" className={buttonLooks.normal}>
                <Icon name="folder-simple" />
                {projects[project]}
                <Down />
              </button>
            }
          />
          <ChoiceMenu
            name="Status"
            choices={statusChoices}
            chosen={fields.status}
            onPick={status => set({ status })}
            trigger={
              <button type="button" className={buttonLooks.normal}>
                <Status id={fields.status} />
                <Down />
              </button>
            }
          />
          <ChoiceMenu
            name="Assignee"
            choices={personChoices}
            chosen={fields.assignee}
            onPick={assignee => set({ assignee })}
            trigger={
              <button type="button" className={buttonLooks.normal}>
                <Face name={fields.assignee} />
                {fields.assignee}
                <Down />
              </button>
            }
          />
          <ChoiceMenu
            name="Due"
            choices={dueChoices()}
            chosen={fields.due}
            onPick={due => set({ due })}
            trigger={
              <button type="button" className={buttonLooks.normal}>
                <Icon name="calendar-blank" />
                {fields.due ? dueText(fields.due) : 'No date'}
                <Down />
              </button>
            }
          />
        </div>
        <div className={endsClass}>
          <button type="button" className={buttonLooks.normal} onClick={close}>
            Cancel
          </button>
          <button className={buttonLooks.main}>Create task</button>
        </div>
      </form>
    </Dialog>
  )
}
