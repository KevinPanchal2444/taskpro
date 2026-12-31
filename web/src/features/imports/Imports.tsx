import '../../i18n/import'
import '../../i18n/settings'
import { useMutation, useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { FormattedMessage } from 'react-intl'
import { ask } from '../../api/ask'
import type { ImportState, WorkspaceBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { Button } from '../../ui/Button'
import { Empty } from '../../ui/Empty'
import { Moment } from '../../ui/Moment'
import { MarginPart } from '../../ui/small'
import { nameClass, noteClass, rowClass, wordsClass } from '../projects'
import { SettingsHead } from '../workspaces'
import { archives, ChooseFile, tables } from './ChooseFile'
import { useFile } from './useFile'

/** Everything that was brought into the workspace, the newest first, and the way to bring more. */
export function Imports({ workspace }: { workspace: WorkspaceBody }) {
  const { id: workspace_id, slug } = workspace
  const { data } = useSuspenseQuery(queries.imports(workspace_id))
  const client = useQueryClient()
  const navigate = useNavigate()
  const send = useFile(workspace_id)
  const open = (id: string) => navigate({ to: '/w/$slug/settings/import/$id', params: { slug, id } })
  const begin = async (file: File) => {
    const source = /\.zip$/i.test(file.name) ? 'taskpro' : 'csv'
    // An import without a file is one whose upload has failed before. It is used again, so that no empty ones gather.
    const empty = data.find(i => i.source === source && i.state === 'draft' && !i.file_name)
    const { id } = empty ?? (await ask('POST /workspaces/{workspace_id}/imports', { path: { workspace_id }, body: { source } }))
    void client.invalidateQueries({ queryKey: queries.imports(workspace_id).queryKey, exact: true })
    await send.mutateAsync({ id, file })
    await open(id)
  }
  const fromJira = useMutation({
    mutationFn: async () => (data.find(i => i.source === 'jira' && i.state === 'draft') ?? (await ask('POST /workspaces/{workspace_id}/imports', { path: { workspace_id }, body: { source: 'jira' } }))).id,
    onSuccess: open,
  })
  return (
    <>
      <SettingsHead workspace={workspace} />
      <MarginPart margin={<FormattedMessage id="import.title" />} as="div">
        <p className="max-w-[40rem] px-2 pt-3 pb-3 max-medium:px-4">
          <FormattedMessage id="import.help" />
        </p>
        <div className="px-2 pb-3 max-medium:px-4">
          <ChooseFile accept={`${tables},${archives}`} onChoose={begin} part={send.part} />
        </div>
        <div className="px-2 pb-3 max-medium:px-4">
          <Button working={fromJira.isPending} onClick={() => fromJira.mutate()}>
            <FormattedMessage id="import.jira.begin" />
          </Button>
        </div>
        {!data.length && <Empty text={<FormattedMessage id="import.none" />} />}
      </MarginPart>
      {data.length > 0 && (
        <MarginPart margin={<FormattedMessage id="import.before" />}>
          {data.map(i => (
            <Row key={i.id} slug={slug} of={i} />
          ))}
        </MarginPart>
      )}
    </>
  )
}

function Row({ slug, of: { id, source, file_name, state, created_at } }: { slug: string; of: ImportState }) {
  return (
    <li className={rowClass} data-person-row>
      <span className={wordsClass}>
        <Link to="/w/$slug/settings/import/$id" params={{ slug, id }} className={nameClass} title={file_name ?? undefined}>
          {file_name ?? <FormattedMessage id={source === 'jira' ? 'import.jira' : 'import.nameless'} />}
        </Link>
        <span className={noteClass}>
          <FormattedMessage id={`import.state.${state}`} /> · <Moment at={created_at} />
        </span>
      </span>
    </li>
  )
}
