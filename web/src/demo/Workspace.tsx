import { Outlet, useLocation } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { Entry, EntryHeading, Frame } from '../features/navigation'
import { MoveTask, NewTask, openNewTask, TaskPanel, useOpenTask } from '../features/tasks'
import { projects, tasks } from './tasks'

/** The frame of the prototype, with its invented projects and the task beside the page. */
export function DemoWorkspace() {
  const { open, show } = useOpenTask()
  const task = tasks.use().find(t => t.key === open)
  // The task stays drawn while its sheet slides away.
  const [last, setLast] = useState(task)
  if (task && task !== last) setLast(task)
  const { pathname } = useLocation()
  const project = /\/p\/(\w+)/.exec(pathname)?.[1]
  const close = () => show(undefined)

  useEffect(() => {
    const press = (e: KeyboardEvent) => {
      if (e.defaultPrevented || document.querySelector('[role="dialog"], [role="menu"]')) return
      if (e.key !== 'c' || e.ctrlKey || e.metaKey || e.altKey || (e.target as Element).matches('input, textarea, select')) return
      e.preventDefault()
      openNewTask({ project })
    }
    addEventListener('keydown', press)
    return () => removeEventListener('keydown', press)
  })

  const entries = (
    <>
      <Entry icon="check-square" name="My work" to="/w/$slug" params={{ slug: 'depot' }} />
      <EntryHeading>Projects</EntryHeading>
      {Object.entries(projects).map(([key, name]) => (
        <Entry key={key} icon="folder-simple" name={name} to="/w/$slug/p/$project" params={{ slug: 'depot', project: key }} />
      ))}
      <EntryHeading>Workspace</EntryHeading>
      <Entry icon="users-three" name="People" to="/w/$slug/settings/people" params={{ slug: 'depot' }} />
    </>
  )
  const panel = last && <TaskPanel key={last.key} task={last} onClose={close} />
  return (
    <>
      <Frame place="Riverside depot" entries={entries} onGround={!!project} task={{ open: task?.key, title: last?.title, panel, onClose: close }}>
        <Outlet />
      </Frame>
      <NewTask />
      <MoveTask />
    </>
  )
}
