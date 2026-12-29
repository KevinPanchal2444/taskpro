import type { ComponentProps, ReactNode } from 'react'
import { FormattedMessage } from 'react-intl'
import { Text } from '../../editor/Text'
import { Button, endsClass } from '../../ui/Button'
import { Dialog } from '../../ui/Dialog'
import { Moment } from '../../ui/Moment'
import type { Theirs } from './Description'

type Props = {
  open: boolean
  mine: string
  theirs: Theirs
  around: Pick<ComponentProps<typeof Text>, 'nameOf' | 'taskLink'>
  onMine: () => void
  onTheirs: () => void
  /** Go on writing, with theirs in front of one. This is also what Esc does, because it loses nothing. */
  onEdit: () => void
}

/** Two people have changed the same text. Both are shown whole, and nothing is saved before the later one decides. */
export function Conflict({ open, mine, theirs: { task, who, at }, around, onMine, onTheirs, onEdit }: Props) {
  const name = who ?? <FormattedMessage id="history.somebody" />
  const side = (title: ReactNode, text: string) => (
    <section className="min-w-0 rounded-card bg-sheet p-3 inset-ring inset-ring-line">
      <h3 className="pb-2 text-interface font-[620]">{title}</h3>
      {/* eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- it scrolls, also with the keyboard */}
      <div className="max-h-[40dvh] overflow-auto" tabIndex={0}>
        {text ? <Text text={text} {...around} /> : <FormattedMessage id="task.field.none" />}
      </div>
    </section>
  )
  return (
    <Dialog title={<FormattedMessage id="conflict.title" values={{ who: name }} />} open={open} onClose={onEdit} wide>
      <div className="mt-3 grid grid-cols-2 gap-3 max-medium:grid-cols-[minmax(0,1fr)]">
        {side(<FormattedMessage id="conflict.mine" />, mine)}
        {side(
          <>
            <FormattedMessage id="conflict.theirs" values={{ who: name }} />
            {at && (
              <span className="font-[400] text-muted">
                {' · '}
                <Moment at={at} />
              </span>
            )}
          </>,
          task.description,
        )}
      </div>
      <div className={endsClass}>
        <Button onClick={onTheirs}>
          <FormattedMessage id="conflict.use.theirs" />
        </Button>
        <Button onClick={onMine}>
          <FormattedMessage id="conflict.use.mine" />
        </Button>
        <Button kind="main" onClick={onEdit}>
          <FormattedMessage id="conflict.edit" />
        </Button>
      </div>
    </Dialog>
  )
}
