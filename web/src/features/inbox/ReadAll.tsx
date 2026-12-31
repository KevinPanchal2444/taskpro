import { useQuery } from '@tanstack/react-query'
import { FormattedMessage } from 'react-intl'
import { queries } from '../../api/queries'
import { Button } from '../../ui/Button'
import { say } from '../../ui/messages'
import { keepFocus } from '../../ui/useKeptFocus'
import { useRead } from './useRead'

/** There as long as something is unread. */
export function ReadAll({ workspace }: { workspace: string }) {
  const { data } = useQuery(queries.unread(workspace))
  const read = useRead(workspace)
  if (!data?.unread) return null
  const readAll = () =>
    read.mutate(
      { all: true },
      {
        onSuccess: ({ at }) => {
          if (!at) return
          say(<FormattedMessage id="inbox.read" />, { name: <FormattedMessage id="action.undo" />, run: () => read.mutate({ undo: at }) })
          keepFocus('main')
        },
      },
    )
  return (
    <Button working={read.isPending} onClick={readAll}>
      <FormattedMessage id="inbox.read_all" />
    </Button>
  )
}
