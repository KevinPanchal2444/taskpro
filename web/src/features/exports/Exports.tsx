import '../../i18n/export'
import { useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import { exportOf } from '../../api/files'
import type { ExportState, ProjectBody, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { Reason } from '../../api/Reason'
import { useChange } from '../../api/useChange'
import { Button, buttonLooks } from '../../ui/Button'
import { Empty } from '../../ui/Empty'
import { Wrong } from '../../ui/fields'
import { Day, Moment } from '../../ui/Moment'
import { MarginPart } from '../../ui/small'
import { useSize } from '../../ui/useSize'
import { nameClass, noteClass, rowClass, wordsClass } from '../projects'

const reasons = ['no_permission', 'stopped_often', 'storage_full', 'too_long'] as const

/** What can be taken out as a file, and the files that are ready. With a project only what belongs to it. */
export function Exports({ workspace, project }: { workspace: WorkspaceBody; project?: ProjectBody }) {
  const { data } = useSuspenseQuery(queries.exports(workspace.id))
  const { data: projects } = useSuspenseQuery(queries.projects(workspace.id))
  const { formatMessage } = useIntl()
  const all = project ? data.filter(e => e.project_id === project.id) : data
  const may = (what: string) => workspace.permissions.includes(what)
  const nameOf = ({ kind, project_id }: ExportState) =>
    kind === 'project' ? ((project ?? projects.find(p => p.id === project_id))?.name ?? formatMessage({ id: 'export.gone' })) : formatMessage({ id: kind === 'audit' ? 'export.audit' : 'export.everything' })
  return (
    <>
      {project && <Begin workspace={workspace.id} kind="project" project={project.id} all={all} />}
      {!project && may('workspace.export') && <Begin workspace={workspace.id} kind="workspace" all={all} />}
      {!project && may('audit.read') && <Begin workspace={workspace.id} kind="audit" all={all} />}
      <MarginPart margin={<FormattedMessage id="export.done" />} as={all.length ? 'ul' : 'div'}>
        {all.map(e => (
          <ExportRow key={e.id} of={e} name={nameOf(e)} address={exportOf(workspace.id, e.id)} />
        ))}
        {!all.length && <Empty text={<FormattedMessage id="export.none" />} />}
      </MarginPart>
    </>
  )
}

const looks = {
  project: { margin: 'export.title', help: 'export.project.help', button: 'export.project.begin' },
  workspace: { margin: 'export.workspace', help: 'export.help', button: 'export.workspace.begin' },
  audit: { margin: 'export.audit', help: 'export.audit.help', button: 'export.audit.begin' },
} as const

function Begin({ workspace: workspace_id, kind, project, all }: { workspace: string; kind: ExportState['kind']; project?: string; all: ExportState[] }) {
  const client = useQueryClient()
  const { margin, help, button } = looks[kind]
  const isUnderway = all.some(e => e.kind === kind && /waiting|running/.test(e.state))
  const begin = useChange({
    mutationFn: () => ask('POST /workspaces/{workspace_id}/exports', { path: { workspace_id }, body: { kind, project_id: project } }),
    onSettled: () => client.invalidateQueries({ queryKey: queries.exports(workspace_id).queryKey }),
  })
  return (
    <MarginPart margin={<FormattedMessage id={margin} />} as="div">
      <div className="grid max-w-[40rem] justify-items-start gap-3 px-2 pt-3 pb-4 max-medium:px-4">
        <p>
          <FormattedMessage id={help} />
        </p>
        {/* It stays where it is while one is being prepared, so that the focus does not get lost. */}
        <Button working={begin.isPending || isUnderway} onClick={() => !begin.isPending && !isUnderway && begin.mutate()}>
          <FormattedMessage id={button} />
        </Button>
        <div role="alert" className="*:p-0">
          {begin.error && (
            <Wrong>
              <Reason fault={begin.error} changing />
            </Wrong>
          )}
        </div>
      </div>
    </MarginPart>
  )
}

/** A file that is being prepared or ready. The copy of one's own data looks the same. */
export function ExportRow({ of: { state, problem, size_bytes, created_at, expires_at }, name, address }: { of: Omit<ExportState, 'kind' | 'project_id'>; name: string; address: string }) {
  const size = useSize()
  const { formatMessage } = useIntl()
  const reason = reasons.find(r => r === problem) ?? 'other'
  return (
    <li className={rowClass} data-person-row data-export={state}>
      <span className={wordsClass}>
        <span className={nameClass} title={name}>
          {name}
        </span>
        <span className={noteClass} role="status">
          <Moment at={created_at} /> ·{' '}
          {state === 'finished' ? (
            <>
              {size(size_bytes ?? 0)} · <FormattedMessage id="export.until" values={{ date: <Day day={expires_at.slice(0, 10)} /> }} />
            </>
          ) : state === 'failed' ? (
            <FormattedMessage id={`export.failed.${reason}`} />
          ) : (
            <FormattedMessage id={`export.state.${state}`} />
          )}
        </span>
      </span>
      {state === 'finished' && (
        <a href={address} download className={buttonLooks.normal} aria-label={formatMessage({ id: 'export.download.name' }, { name })}>
          <FormattedMessage id="export.download" />
        </a>
      )}
    </li>
  )
}
