import { useEffect, useState } from 'react'
import { FormattedMessage } from 'react-intl'
import { useDialog } from '../../api/useDialog'
import { Button } from '../../ui/Button'
import { Part, type Open } from './parts'

/** The tasks that this one has to do with. Whoever may only change the other one links the two from there. */
export function Links({ mayEdit, ...open }: Open & { mayEdit: boolean }) {
  const list = useDialog(() => import('./LinkList').then(m => m.LinkList))
  const dialog = useDialog(() => import('./AddLink').then(m => m.AddLink))
  const [isAdding, setAdding] = useState(false)
  const count = open.task.links.length
  useEffect(() => {
    if (count) void list.load()
  }, [!count]) // eslint-disable-line react-hooks/exhaustive-deps -- `load` is another one each time
  if (!count && !mayEdit) return null
  const add = () => {
    void dialog.load()
    setAdding(true)
  }
  return (
    <Part isPage={open.isPage} name={<FormattedMessage id="links.name" />}>
      {/* The place is there before the list, so that nothing below it jumps. */}
      {count > 0 && <div style={{ minHeight: `${count * 2}rem` }}>{list.show({ ...open, mayEdit })}</div>}
      {mayEdit && (
        <Button working={dialog.isLoading} onClick={add} data-add-link="">
          <FormattedMessage id="links.add" />
        </Button>
      )}
      {dialog.show({ ...open, open: isAdding, onClose: () => setAdding(false) })}
    </Part>
  )
}
