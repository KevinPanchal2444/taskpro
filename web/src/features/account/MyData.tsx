import '../../i18n/export'
import { queryOptions, useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../../api/Area'
import { ask } from '../../api/ask'
import { Reason } from '../../api/Reason'
import { useChange } from '../../api/useChange'
import { useDialog } from '../../api/useDialog'
import { Button } from '../../ui/Button'
import { Wrong } from '../../ui/fields'
import { formClass, MarginPart } from '../../ui/small'
import { ExportRow } from '../exports'

const copies = queryOptions({
  queryKey: ['me', 'exports'],
  queryFn: async ({ signal }) => (await ask('GET /me/exports', { signal })).items,
  refetchInterval: ({ state: { data } }) => (data?.some(c => c.state === 'waiting' || c.state === 'running') ? 2_000 : false),
})

/** A copy of everything that the server knows about the person, and the way out. */
export const MyData = () => (
  <>
    <MarginPart margin={<FormattedMessage id="data.copy" />} as="div">
      <Area failed={<FormattedMessage id="data.copy.failed" />}>
        <Copy />
      </Area>
    </MarginPart>
    <MarginPart margin={<FormattedMessage id="data.delete" />} as="div">
      <Delete />
    </MarginPart>
  </>
)

function Copy() {
  const { formatMessage } = useIntl()
  const client = useQueryClient()
  const { data } = useSuspenseQuery(copies)
  const isUnderway = data.some(c => /waiting|running/.test(c.state))
  const begin = useChange({
    mutationFn: () => ask('POST /me/exports'),
    onSettled: () => client.invalidateQueries({ queryKey: copies.queryKey }),
  })
  return (
    <>
      <div className={formClass}>
        <p className="pt-3">
          <FormattedMessage id="data.copy.help" />
        </p>
        <div className="mt-3">
          <Button working={begin.isPending || isUnderway} onClick={() => !begin.isPending && !isUnderway && begin.mutate()}>
            <FormattedMessage id="data.copy.begin" />
          </Button>
        </div>
        <div role="alert" className="*:px-0 *:pt-2 *:pb-0">
          {begin.error && (
            <Wrong>
              <Reason fault={begin.error} changing />
            </Wrong>
          )}
        </div>
      </div>
      <ul>
        {data.map(c => (
          <ExportRow key={c.id} of={c} name={formatMessage({ id: 'data.copy.name' })} address={`/api/v1/me/exports/${c.id}/content`} />
        ))}
      </ul>
    </>
  )
}

function Delete() {
  const dialog = useDialog(() => import('./DeleteAccount').then(m => m.DeleteAccount))
  const [isOpen, setIsOpen] = useState(false)
  return (
    <div className={formClass}>
      <p className="pt-3">
        <FormattedMessage id="data.delete.help" />
      </p>
      <div className="mt-3">
        <Button
          working={dialog.isLoading}
          onClick={() => {
            setIsOpen(true)
            void dialog.load()
          }}
        >
          <FormattedMessage id="data.delete.begin" />
        </Button>
      </div>
      {dialog.show({ open: isOpen, onClose: () => setIsOpen(false) })}
    </div>
  )
}
