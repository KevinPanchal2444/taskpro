import { useSuspenseQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { contentOf, isPicture, previewOf } from '../../../api/files'
import type { FileItem } from '../../../api/gen/types'
import { queries } from '../../../api/queries'
import { useDialog } from '../../../api/useDialog'
import { IconButton } from '../../../ui/Button'
import { Moment } from '../../../ui/Moment'
import { Picture } from '../../../ui/Picture'
import type { Open } from '../parts'
import { useSize } from '../../../ui/useSize'
import { view } from './viewing'

type Props = Open & { mayAttach: boolean; mayModerate: boolean; returnTo: () => HTMLElement | null }

/** The files of a task. Whoever uploaded one can delete it, and whoever may moderate. */
export function List({ mayAttach, mayModerate, returnTo, ...open }: Props) {
  const { workspace, task } = open
  const { id: me } = useSuspenseQuery(queries.me).data
  const [deleting, setDeleting] = useState<{ file: FileItem; open: boolean }>()
  const dialog = useDialog(() => import('./DeleteFile').then(m => m.DeleteFile))
  const remove = (file: FileItem) => {
    void dialog.load()
    setDeleting({ file, open: true })
  }
  return (
    <>
      <ul>
        {task.files.map(file => (
          <Row key={file.id} {...open} file={file} onDelete={mayModerate || (mayAttach && file.uploaded_by === me) ? () => remove(file) : undefined} />
        ))}
      </ul>
      {deleting && dialog.show({ workspace: workspace.id, task: task.id, ...deleting, onClose: () => setDeleting({ ...deleting, open: false }), returnTo })}
    </>
  )
}

const openClass = '-ms-1 flex min-w-0 flex-1 items-center gap-3 rounded-control p-1 text-start text-inherit no-underline hover:bg-hover'

function Row({ workspace, task, words, file, onDelete }: Open & { file: FileItem; onDelete?: () => void }) {
  const { formatMessage } = useIntl()
  const size = useSize()
  const { id, name, size_bytes, uploaded_by, created_at } = file
  const inside = (
    <>
      <Tile workspace={workspace.id} file={file} />
      <span className="grid min-w-0">
        <span className="truncate" title={name}>
          {name}
        </span>
        <span className="truncate text-small text-muted">
          {size(size_bytes)}
          {' · '}
          {words.people.get(uploaded_by)?.name ?? <FormattedMessage id="history.somebody" />}
          {' · '}
          <Moment at={created_at} />
        </span>
      </span>
    </>
  )
  return (
    <li className="flex min-h-[3.25rem] items-center gap-2" data-file={id}>
      {isPicture(file) ? (
        <button type="button" className={openClass} onClick={() => view(task.id, file)}>
          {inside}
        </button>
      ) : (
        <a className={openClass} href={contentOf(workspace.id, id)} download={name}>
          {inside}
        </a>
      )}
      {onDelete && <IconButton icon="trash" name={formatMessage({ id: 'file.delete.this' }, { name })} onClick={onDelete} />}
    </li>
  )
}

const tileClass = 'size-[2.5rem] shrink-0 rounded-box bg-hover'

/** The picture small, or the ending of the name, such as PDF. The name stands beside it. */
function Tile({ workspace, file }: { workspace: string; file: FileItem }) {
  if (isPicture(file)) return <Picture address={previewOf(workspace, file.id)} alt="" className={`${tileClass} object-cover`} />
  const ending = /\.([^.]{1,4})$/.exec(file.name)?.[1]?.toUpperCase()
  return (
    <span className={`${tileClass} grid place-items-center text-[0.6875rem] font-[620] text-muted`} aria-hidden="true">
      {ending}
    </span>
  )
}
