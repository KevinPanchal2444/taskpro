import '../../i18n/import'
import '../../i18n/work'
import { useIsMutating, useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Fragment } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { ask } from '../../api/ask'
import type { ImportAnswerBody, Result, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { Reason } from '../../api/Reason'
import { useChange } from '../../api/useChange'
import { Button, buttonLooks } from '../../ui/Button'
import { Wrong } from '../../ui/fields'
import { MarginPart } from '../../ui/small'
import { SettingsHead } from '../workspaces'
import { archives, ChooseFile, tables } from './ChooseFile'
import { ChooseProjects, Connection, IntoFields, isLookedAt, NotInExport, NotTaken } from './Jira'
import { Problems } from './Problems'
import { Columns, FormatPart, IntoPeople, IntoPriorities, IntoStatuses, ProjectPart } from './Settings'
import { useFile } from './useFile'
import { configuring } from './useSettle'

/** One import: what is in the file, what becomes of it, a trial run, and the run itself. */
export function Import({ workspace, id }: { workspace: WorkspaceBody; id: string }) {
  const { data } = useSuspenseQuery(queries.import(workspace.id, id))
  return (
    <>
      <SettingsHead workspace={workspace} />
      {data.source === 'jira' && (
        <div className="px-4 pb-2 medium:ps-[calc(var(--margin-column)+2.5rem)]">
          <AllImports slug={workspace.slug} />
        </div>
      )}
      {data.source === 'jira' ? <FromJira workspace={workspace} data={data} /> : <FromFile workspace={workspace} data={data} />}
    </>
  )
}

const AllImports = ({ slug }: { slug: string }) => (
  <Link to="/w/$slug/settings/import" params={{ slug }}>
    <FormattedMessage id="import.all" />
  </Link>
)

type Props = { workspace: WorkspaceBody; data: ImportAnswerBody }

/** First everything is chosen and then comes the button. What a run has to say stands above that, where it is seen. */
const isTold = ({ state, problem }: ImportAnswerBody) => state !== 'draft' || !!problem

function FromJira({ workspace, data }: Props) {
  const props = { workspace: workspace.id, data }
  const run = <RunPart workspace={workspace} data={data} />
  const isRunning = data.state === 'running'
  const isKnown = isLookedAt(data)
  const from = (data.mapping.projects ?? []).map(p => p.from).sort()
  return (
    <>
      {isTold(data) && run}
      {!isRunning && (
        <>
          <Connection key={data.options.address} {...props} />
          <ChooseProjects {...props} />
          {isKnown && (
            <>
              {from.map(key => (
                <Fragment key={key}>
                  <ProjectPart {...props} from={key} />
                  <IntoStatuses {...props} from={key} />
                </Fragment>
              ))}
              <IntoFields {...props} />
              <IntoPriorities {...props} />
              <IntoPeople {...props} />
              <NotTaken data={data} />
            </>
          )}
        </>
      )}
      {!isTold(data) && isKnown && data.has_token && run}
    </>
  )
}

function FromFile({ workspace, data }: Props) {
  const send = useFile(workspace.id)
  const props = { workspace: workspace.id, data }
  const isExport = data.source === 'taskpro'
  const from = (data.options.projects ?? []).toSorted()
  const isRunning = data.state === 'running'
  const run = <RunPart workspace={workspace} data={data} />
  const has = (name: string) => data.options.columns?.includes(name)
  return (
    <>
      <MarginPart margin={<FormattedMessage id="import.file" />} as="div">
        <div className="grid justify-items-start gap-3 px-2 pt-3 pb-3 max-medium:px-4">
          <AllImports slug={workspace.slug} />
          <p className="max-w-full wrap-anywhere">
            <strong className="font-[600]">{data.file_name ?? <FormattedMessage id="import.nameless" />}</strong>
            {data.file_name && (
              <>
                {' · '}
                <FormattedMessage id={isExport ? 'import.export.tasks' : 'import.file.tasks'} values={{ count: data.found.tasks }} />
              </>
            )}
          </p>
          {!isRunning && <ChooseFile accept={isExport ? archives : tables} isNewer={!!data.file_name} part={send.part} onChoose={file => send.mutateAsync({ id: data.id, file })} />}
        </div>
      </MarginPart>
      {data.file_name && (
        <>
          {isTold(data) && run}
          {/* While it runs, nobody can change what it does. */}
          {!isRunning && isExport && (
            <>
              <ChooseProjects {...props} />
              {from.map(key => (
                <Fragment key={key}>
                  <ProjectPart {...props} from={key} />
                  <IntoStatuses {...props} from={key} />
                </Fragment>
              ))}
              <IntoPeople {...props} />
              <NotInExport />
            </>
          )}
          {!isRunning && !isExport && (
            <>
              <FormatPart {...props} />
              <Columns {...props} />
              <ProjectPart {...props} />
              {has('status') && <IntoStatuses {...props} />}
              {(has('assignee') || has('author')) && <IntoPeople {...props} />}
              {has('priority') && <IntoPriorities {...props} />}
            </>
          )}
          {!isTold(data) && run}
        </>
      )}
    </>
  )
}

const reasons = ['content_missing', 'export_newer', 'export_too_large', 'jira_address', 'jira_blocked', 'jira_certificate', 'jira_cloud', 'jira_token', 'jira_too_much', 'jira_unreachable', 'key_taken', 'no_export', 'no_permission', 'no_table', 'project_gone', 'project_missing', 'stopped_often', 'storage_full', 'too_long', 'too_many_columns', 'too_many_rows'] as const

function RunPart({ workspace: { id: workspace_id, slug }, data }: { workspace: WorkspaceBody; data: ImportAnswerBody }) {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const { id, state, is_trial, total, done, result, problem } = data
  const { data: projects } = useSuspenseQuery(queries.projects(workspace_id))
  const isSettling = useIsMutating({ mutationKey: configuring(id) }) > 0
  const isRunning = state === 'running'
  const step = useChange({
    mutationFn: (to: 'check' | 'start' | 'cancel') => ask(`POST /workspaces/{workspace_id}/imports/{id}/${to}`, { path: { workspace_id, id } }),
    onSettled: () => client.invalidateQueries({ queryKey: queries.imports(workspace_id).queryKey }),
  })
  const button = (to: 'check' | 'start' | 'cancel', name: Parameters<typeof FormattedMessage>[0]['id'], kind?: 'main') => (
    <Button kind={kind} disabled={isSettling} working={step.isPending && step.variables === to} onClick={() => !step.isPending && step.mutate(to)}>
      <FormattedMessage id={name} values={{ count: result.created + result.changed }} />
    </Button>
  )
  const into = projects.filter(p => data.mapping.projects?.some(m => m.id === p.id))
  const isKnown = isLookedAt(data)
  const mayAsk = data.source !== 'jira' || data.has_token
  const reason = reasons.find(r => r === problem) ?? 'other'
  return (
    <MarginPart margin={<FormattedMessage id="import.run" />} as="div">
      <div className="grid max-w-[40rem] gap-3 px-2 pt-3 pb-4 max-medium:px-4" data-import={state}>
        <div role="status" className="grid gap-2">
          {state === 'draft' && !problem && (
            <p>
              <FormattedMessage id="import.check.help" />
            </p>
          )}
          {isRunning && (
            <p>
              <FormattedMessage id={!isKnown ? 'import.jira.looking' : is_trial ? 'import.checking' : 'import.running'} />
            </p>
          )}
          {state === 'ready' && <Counted result={result} isTrial />}
          {/^(finished|cancelled|failed)$/.test(state) && (
            <>
              <p className="font-[600]">
                <FormattedMessage id={`import.state.${state}`} />
              </p>
              <Counted result={result} />
            </>
          )}
        </div>
        {isRunning && (
          <div className="grid gap-1">
            <progress className="w-full accent-action" max={total ?? undefined} value={total === null ? undefined : done} aria-label={formatMessage({ id: 'import.progress' })} />
            {total !== null && (
              <p className="text-small text-muted tabular-nums">
                <FormattedMessage id="import.done" values={{ done, total }} />
              </p>
            )}
          </div>
        )}
        <div role="alert" className="*:p-0">
          {(step.error || (problem && !isRunning)) && (
            <Wrong>{step.error ? <Reason fault={step.error} changing /> : <FormattedMessage id={`import.failed.${reason}`} />}</Wrong>
          )}
        </div>
        <div className="flex flex-wrap gap-2">
          {state === 'draft' && mayAsk && (isKnown || !!problem) && button('check', isKnown ? 'import.check' : 'action.try_again', 'main')}
          {state === 'ready' && button('start', 'import.start', 'main')}
          {isRunning && button('cancel', is_trial ? 'import.stop.check' : 'import.stop')}
          {(state === 'failed' || state === 'cancelled') && !is_trial && mayAsk && button('start', 'import.go_on', 'main')}
          {mayAsk && /^(ready|finished|failed|cancelled)$/.test(state) && button('check', 'import.check.again')}
          {!is_trial &&
            !isRunning &&
            into.map(p => (
              <Link key={p.id} to="/w/$slug/p/$key" params={{ slug, key: p.key }} className={buttonLooks.normal}>
                <FormattedMessage id="import.open" values={{ name: p.name }} />
              </Link>
            ))}
        </div>
      </div>
      {!isRunning && state !== 'draft' && <Problems workspace={workspace_id} data={data} />}
    </MarginPart>
  )
}

const counted = ['created', 'changed', 'unchanged', 'left_out', 'comments', 'files', 'links'] as const satisfies (keyof Result)[]

/** What the run has done, or what it would do. Nothing is said about what there is none of. */
function Counted({ result, isTrial }: { result: Result; isTrial?: boolean }) {
  const some = counted.filter(name => result[name] > 0)
  return (
    <>
      {isTrial && (
        <p>
          <FormattedMessage id="import.would" />
        </p>
      )}
      <ul className="grid list-disc gap-1 ps-4">
        {some.map(name => (
          <li key={name}>
            <FormattedMessage id={`import.count.${name}`} values={{ count: result[name] }} />
          </li>
        ))}
        {!some.length && (
          <li>
            <FormattedMessage id="import.count.none" />
          </li>
        )}
      </ul>
    </>
  )
}
