import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useId, useRef, type RefObject } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { isPicture } from '../../../api/files'
import { queries } from '../../../api/queries'
import { Reason } from '../../../api/Reason'
import { RequestFault } from '../../../api/request'
import { useDialog } from '../../../api/useDialog'
import type { Writer } from '../../../editor/Writer'
import { Button } from '../../../ui/Button'
import { announce, complain } from '../../../ui/messages'
import type { Open } from '../parts'
import { cancel, uploads, type Target } from './store'

type Around = Pick<Open, 'workspace' | 'task'>

function useUploads({ workspace, task }: Around, place: string, isAttached: boolean, writer?: RefObject<Writer | null>) {
  const client = useQueryClient()
  const { formatMessage } = useIntl()
  const button = useRef<HTMLButtonElement>(null)
  const most = useQuery(queries.about).data?.max_file_bytes ?? Infinity
  const lines = uploads.use().filter(u => u.place === place)
  const add = (files: File[]) => {
    const to: Target = {
      place,
      workspace: workspace.id,
      project: task.project_id,
      task: isAttached ? task.id : undefined,
      most,
      onCome: file => {
        writer?.current?.insert({ id: file.id, name: file.name, isPicture: isPicture(file) })
        if (isAttached) void client.invalidateQueries({ queryKey: queries.task(workspace.id, task.id).queryKey, exact: true })
      },
      onEnd: count => announce(formatMessage({ id: 'file.added' }, { count })),
    }
    import('./sending').then(
      ({ upload }) => upload(to, files),
      () => complain(<Reason fault={new RequestFault('not_loaded')} />),
    )
  }
  return { add, lines, button, stop: () => cancel(u => u.place === place) }
}

/** Files of the task itself. They go on when somebody looks at another task. */
export const useTaskUploads = (around: Around) => useUploads(around, `task:${around.task.id}`, true)

/**
 * Files for a text that is being written: a picture or a link at the cursor. `isAttached`: they are files of the task at
 * once; a new comment takes its own along when it is sent. They end with the field.
 */
export function useTextUploads(around: Around, writer: RefObject<Writer | null>, isAttached: boolean) {
  const place = useId()
  useEffect(() => () => cancel(u => u.place === place), [place])
  return useUploads(around, place, isAttached, writer)
}
type Uploading = ReturnType<typeof useUploads>

/** Opens the window of the system for choosing files. */
export function ChooseFiles({ add, button }: Pick<Uploading, 'add' | 'button'>) {
  const input = useRef<HTMLInputElement>(null)
  return (
    <>
      <input
        ref={input}
        type="file"
        multiple
        hidden
        onChange={e => {
          add([...e.target.files!])
          e.target.value = '' // so that the same file can be chosen again
        }}
      />
      <Button ref={button} onClick={() => input.current!.click()}>
        <FormattedMessage id="file.add" />
      </Button>
    </>
  )
}

/** A line for each file that is on its way or has not arrived. */
export function Uploads({ lines, button }: Pick<Uploading, 'lines' | 'button'>) {
  const list = useDialog(() => import('./Lines').then(m => m.Lines))
  const { load } = list
  const isEmpty = !lines.length
  useEffect(() => void (isEmpty || load()), [isEmpty]) // eslint-disable-line react-hooks/exhaustive-deps -- `load` is another one each time
  return isEmpty || list.show({ lines, button })
}
