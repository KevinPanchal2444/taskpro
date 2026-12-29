import { useQueryClient } from '@tanstack/react-query'
import { useParams, useSearch } from '@tanstack/react-router'
import { useCallback, useEffect, useState } from 'react'
import type { WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { Reason } from '../../api/Reason'
import { RequestFault } from '../../api/request'
import { useDialog } from '../../api/useDialog'
import { complain } from '../../ui/messages'
import { singleKeys } from '../../ui/singleKeys'
import { loadNewProject } from '../projects'
import { loadKeyMenu, type MenuField } from '../tasks'
import { rememberProject } from './lastProject'
import { open, opened } from './opened'

const fieldOfKey: Record<string, MenuField> = { s: 'status_id', a: 'assignee_id', p: 'priority', d: 'due_date', l: 'label_ids' }

/** On a Greek or Russian keyboard the letter that stands at the same place on an English one. */
const letterOf = (e: KeyboardEvent) => (/^\p{L}$/u.test(e.key) && !/^\p{Script=Latin}$/u.test(e.key) && /^Key[A-Z]$/.test(e.code) ? e.code.slice(3).toLowerCase() : e.key)

/** The keys that work on every page of a workspace, and the dialogs that they and some buttons open. */
export function Shortcuts({ workspace }: { workspace: WorkspaceBody }) {
  const client = useQueryClient()
  const { key } = useParams({ strict: false })
  const { task: beside } = useSearch({ strict: false }) as { task?: string }
  const projectKey = (key ?? beside)?.replace(/-\d+$/, '')
  const now = opened.use()
  const [aim, setAim] = useState<{ task: string; field: MenuField; place: DOMRect; back: Element | null }>()
  const dialogs = {
    task: useDialog(() => import('./NewTask').then(m => m.NewTask)),
    search: useDialog(() => import('./Commands').then(m => m.Commands)),
    keys: useDialog(() => import('./Keys').then(m => m.Keys)),
    project: useDialog(loadNewProject),
  }
  const menu = useDialog(loadKeyMenu)
  /** First everything that the menu needs. If something is missing, no key may stay switched off. */
  const openMenu = async (id: string) => {
    try {
      const [task] = await Promise.all([client.ensureQueryData(queries.task(workspace.id, id)), loadKeyMenu()])
      await client.ensureQueryData(queries.project(workspace.id, task.project_id))
      await menu.load()
    } catch (e) {
      setAim(undefined)
      complain(<Reason fault={e instanceof RequestFault ? e : new RequestFault('not_loaded')} />)
    }
  }

  useEffect(() => {
    const project = client.getQueryData(queries.projects(workspace.id).queryKey)?.find(p => p.key === projectKey)
    if (project) rememberProject(workspace.id, project.id)
  }, [client, workspace.id, projectKey])
  useEffect(() => () => open(undefined), [])
  useEffect(() => {
    if (now) void dialogs[now].load()
    // eslint-disable-next-line react-hooks/exhaustive-deps -- once for each opening; `load` remembers what it has
  }, [now])

  useEffect(() => {
    const press = (e: KeyboardEvent) => {
      // Also while what a key has opened is on its way: the next letters are meant for it.
      if (e.defaultPrevented || now || aim || document.querySelector('[role="dialog"], [role="menu"]')) return
      const key = letterOf(e)
      if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && key.toLowerCase() === 'k') {
        e.preventDefault()
        return open('search')
      }
      const from = e.target as HTMLElement
      if (e.ctrlKey || e.metaKey || e.altKey || from.closest('input, textarea, select, [contenteditable="true"]')) return
      // Whoever goes on typing while a text is sent means the text, whose field has no focus for that moment.
      if (from === document.body && document.querySelector('[data-sending]')) return
      const step = { ArrowDown: 1, j: 1, ArrowUp: -1, k: -1 }[key]
      if (key.startsWith('Arrow') ? !from.closest('[data-task-row]') : !singleKeys.get()) return
      const field = Object.hasOwn(fieldOfKey, key) && fieldOfKey[key]
      const target = field && aimAt(field)
      if (step) goOn(step)
      else if (e.repeat) return
      else if (key === 'c') open('task')
      else if (key === '?') open('keys')
      else if (key === 'e') document.querySelector<HTMLElement>('[data-edit-description]')?.click()
      else if (target) {
        setAim({ ...target, field, back: document.activeElement })
        void openMenu(target.task)
      } else return
      e.preventDefault()
    }
    addEventListener('keydown', press)
    return () => removeEventListener('keydown', press)
  })

  const back = aim?.back
  const onClosed = useCallback(() => {
    setAim(undefined)
    // After the dialog for another day, which gives the focus to the page.
    setTimeout(() => {
      const isFree = !document.activeElement || document.activeElement.matches('body, main')
      if (isFree && back instanceof HTMLElement && back.isConnected) back.focus()
    }, 50)
  }, [back])
  const show = (name: 'task' | 'search') => dialogs[name].show({ workspace, projectKey, open: now === name, onClose: () => open() })
  return (
    <>
      {show('task')}
      {show('search')}
      {dialogs.keys.show({ open: now === 'keys', onClose: () => open() })}
      {dialogs.project.show({ workspace, open: now === 'project', onClose: () => open() })}
      {aim && menu.show({ workspace: workspace.id, task: aim.task, field: aim.field, place: aim.place, onClosed })}
    </>
  )
}

/** The task that a letter means: the card or the row with the focus, otherwise the one that is open. */
function aimAt(field: MenuField) {
  const row = document.activeElement?.closest<HTMLElement>('[data-card], [data-row], [data-task-row]')
  const open = [...document.querySelectorAll<HTMLElement>('[data-task]')].find(e => e.checkVisibility())
  const element = row ?? open
  const task = row ? (row.dataset.card ?? row.dataset.row ?? row.dataset.id) : open?.dataset.task
  if (!element || !task) return undefined
  return { task, place: (element.querySelector(`[data-field="${field}"]`) ?? element).getBoundingClientRect() }
}

/** From task to task. The board and the list do it themselves once one of their tasks has the focus. */
function goOn(step: number) {
  const all = [...document.querySelectorAll<HTMLElement>('main [data-card], main [data-row] [data-cell=title], main [data-task-row] [data-open]')]
  const at = all.findIndex(e => e.contains(document.activeElement) || e.closest('[data-task-row]')?.contains(document.activeElement))
  all[at < 0 ? 0 : Math.max(0, Math.min(all.length - 1, at + step))]?.focus()
}
