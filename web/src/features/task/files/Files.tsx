import { useEffect } from 'react'
import { FormattedMessage } from 'react-intl'
import { useDialog } from '../../../api/useDialog'
import { Part, type Open } from '../parts'
import { ChooseFiles, Uploads, type useTaskUploads } from './Uploads'
import { viewing } from './viewing'

type Props = Open & { mayAttach: boolean; mayModerate: boolean; uploading: ReturnType<typeof useTaskUploads> }

/** All files of a task, those of its comments too. */
export function Files({ mayAttach, mayModerate, uploading, ...open }: Props) {
  const { workspace, task, isPage } = open
  const list = useDialog(() => import('./List').then(m => m.List))
  const viewer = useDialog(() => import('./Viewer').then(m => m.Viewer))
  const shown = viewing.use()
  const isViewing = shown.isOpen && shown.task === task.id
  const count = task.files.length
  useEffect(() => {
    if (count) void list.load()
    if (isViewing) void viewer.load()
  }, [!count, isViewing]) // eslint-disable-line react-hooks/exhaustive-deps -- `load` is another one each time
  return (
    <>
      {(count > 0 || mayAttach) && (
        <Part isPage={isPage} name={<FormattedMessage id="file.name" />}>
          {/* The place is there before the list, so that nothing below it jumps. */}
          {count > 0 && (
            <div className="mb-2" style={{ minHeight: `${count * 3.25}rem` }}>
              {list.show({ ...open, mayAttach, mayModerate, returnTo: () => uploading.button.current })}
            </div>
          )}
          <Uploads {...uploading} />
          {mayAttach && <ChooseFiles {...uploading} />}
        </Part>
      )}
      {shown.task === task.id && viewer.show({ workspace: workspace.id, files: task.files, ...shown })}
    </>
  )
}
