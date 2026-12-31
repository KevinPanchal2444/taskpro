import '../../i18n/links'
import { useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import type { LinkItem } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { Reason } from '../../api/Reason'
import { RequestFault } from '../../api/request'
import { Button, endsClass } from '../../ui/Button'
import { Dialog } from '../../ui/Dialog'
import { SelectField, TextField, Wrong } from '../../ui/fields'
import { say } from '../../ui/messages'
import type { Open } from './parts'
import { useLink } from './useLink'

type Props = Pick<Open, 'workspace' | 'task'> & { open: boolean; onClose: () => void }

const kinds: LinkItem['kind'][] = ['blocked_by', 'blocks', 'relates', 'duplicates', 'duplicated_by']
const mostHits = 8

/** First how the two belong together, then the other task: a press on it links them. */
export function AddLink({ open, onClose, ...rest }: Props) {
  return (
    <Dialog title={<FormattedMessage id="links.add.title" values={{ key: rest.task.key }} />} {...{ open, onClose }}>
      <Search onClose={onClose} {...rest} />
    </Dialog>
  )
}

function Search({ workspace, task, onClose }: Omit<Props, 'open'>) {
  const { formatMessage } = useIntl()
  const [kind, setKind] = useState<LinkItem['kind']>('blocked_by')
  const [text, setText] = useState('')
  const [asked, setAsked] = useState('')
  const words = text.trim()
  useEffect(() => {
    const pause = setTimeout(() => setAsked(words), 300)
    return () => clearTimeout(pause)
  }, [words])
  const isAsked = !!words && asked === words
  const { data, error } = useQuery({ ...queries.search(workspace.id, { q: asked }), enabled: isAsked })
  const hits = isAsked ? (data?.items ?? []).filter(t => t.id !== task.id).slice(0, mostHits) : []
  const link = useLink(workspace.id, task.id)
  const choose = ({ id, key }: { id: string; key: string }) =>
    link.mutate(
      { kind, other: id },
      {
        onSuccess: () => {
          onClose()
          say(<FormattedMessage id="links.added" values={{ key, own: task.key }} />)
        },
      },
    )
  const fault = link.error ?? (isAsked && !data ? error : null)
  return (
    <div className="grid grid-cols-[minmax(0,1fr)]">
      <SelectField label={formatMessage({ id: 'links.kind' })} value={kind} onChange={e => (setKind(e.target.value as LinkItem['kind']), link.reset())}>
        {kinds.map(k => (
          <option key={k} value={k}>
            {formatMessage({ id: `links.kind.${k}` }, { key: task.key })}
          </option>
        ))}
      </SelectField>
      <TextField
        type="search"
        label={formatMessage({ id: 'links.other' })}
        help={formatMessage({ id: 'links.other.help' })}
        autoComplete="off"
        spellCheck={false}
        maxLength={200}
        value={text}
        onChange={e => (setText(e.target.value), link.reset())}
        onKeyDown={e => {
          const meant = e.key === 'Enter' && hits.find(t => t.key === data?.meant) // a whole key or its number
          if (meant && !link.isPending) choose(meant)
        }}
      />
      <div role="alert" className="*:px-0 *:pb-1">
        {fault && <Wrong>{fault instanceof RequestFault && fault.code === 'already_exists' ? <FormattedMessage id="links.taken" /> : <Reason fault={fault} changing={!!link.error} />}</Wrong>}
      </div>
      <p role="status" className="text-small text-muted empty:hidden">
        {!words || fault ? null : !data || !isAsked ? <FormattedMessage id="links.searching" /> : hits.length ? <FormattedMessage id="links.found" values={{ count: hits.length }} /> : <FormattedMessage id="links.nothing" />}
      </p>
      <ul>
        {hits.map(t => (
          <li key={t.id}>
            <button type="button" className="flex min-h-[2.25rem] w-full items-center gap-3 rounded-control px-2 text-start hover:bg-hover max-medium:min-h-[3rem]" aria-disabled={link.isPending || undefined} onClick={() => !link.isPending && choose(t)} data-hit={t.key}>
              <span className="shrink-0 text-muted tabular-nums font-stretch-92%">{t.key}</span>
              <span className="min-w-0 truncate" title={t.title}>
                {t.title}
              </span>
            </button>
          </li>
        ))}
      </ul>
      <div className={endsClass}>
        <Button onClick={onClose}>
          <FormattedMessage id="action.cancel" />
        </Button>
      </div>
    </div>
  )
}
