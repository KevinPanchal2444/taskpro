import '../../i18n/state'
import { useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { FormattedDate, FormattedMessage } from 'react-intl'
import { Area } from '../../api/Area'
import { ask } from '../../api/ask'
import type { PartState } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { Reason } from '../../api/Reason'
import { useChange } from '../../api/useChange'
import { Button, buttonLooks } from '../../ui/Button'
import { Icon } from '../../ui/Icon'
import { complain, say } from '../../ui/messages'
import { Moment } from '../../ui/Moment'
import { MarginPart, rowWidthClass } from '../../ui/small'
import { useSize } from '../../ui/useSize'
import { TwoHead } from './parts'
import { problemOf } from './problems'
import { adminQueries } from './queries'

/** What one opens when something is wrong: first what needs somebody, then in short lines what is in order. */
export function State() {
  return (
    <>
      <TwoHead of="state" />
      <Area failed={<FormattedMessage id="admin.state.failed" />}>
        <Parts />
      </Area>
    </>
  )
}

function Parts() {
  const { items, version } = useSuspenseQuery(adminQueries.status).data
  const wrong = items.filter(i => i.state !== 'ok').toSorted((a, b) => Number(b.state === 'wrong') - Number(a.state === 'wrong'))
  const right = items.filter(i => i.state === 'ok')
  return (
    <>
      <MarginPart margin={wrong.length > 0 && <FormattedMessage id="admin.state.wrong" values={{ count: wrong.length }} />} as="div">
        {/* Always there, because a screen reader reads out only what changes in an area that it knows. */}
        <ul aria-live="polite">
          {wrong.map(i => (
            <Trouble key={i.what} item={i} />
          ))}
        </ul>
        {!wrong.length && (
          <p className="px-2 pt-2 max-medium:px-4">
            <FormattedMessage id="admin.state.all_right" />
          </p>
        )}
      </MarginPart>
      <MarginPart margin={<FormattedMessage id="admin.state.right" />}>
        {right.map(i => (
          <Line key={i.what} item={i} />
        ))}
        <li className={lineClass}>
          <span className={partClass}>
            <FormattedMessage id="admin.state.version" />
          </span>
          <span className="min-w-0 wrap-anywhere text-muted">{version}</span>
        </li>
      </MarginPart>
    </>
  )
}

const lineClass = `${rowWidthClass} flex min-h-[2.5rem] flex-wrap items-center gap-x-4 px-2 py-1 max-medium:px-4`
const partClass = 'w-[7rem] shrink-0'

function Trouble({ item }: { item: PartState }) {
  const size = useSize()
  const { what, state, problem, detail, at, bytes, of, count } = item
  const values = { what, detail, count, free: size(bytes), size: size(of), when: at && <Moment at={at} />, code: (words: React.ReactNode) => <code>{words}</code> }
  const { title, advice } = problemOf(what, problem)
  return (
    <li className={`${rowWidthClass} flex gap-3 px-2 pt-2 pb-4 max-medium:px-4`} data-trouble={what}>
      <Icon name="warning" className={`mt-[0.125rem] shrink-0 text-[1.125rem] ${state === 'wrong' ? 'text-danger' : 'text-muted'}`} />
      <div className="min-w-0 flex-1 wrap-anywhere">
        <h3 className="text-interface font-[620]">
          <FormattedMessage id={title} values={values} />
        </h3>
        <p className="pb-2">
          <FormattedMessage id={advice} values={values} />
        </p>
        <Help item={item} />
      </div>
    </li>
  )
}

/** The one button: where one sees more or repairs it, and otherwise a look whether it has helped. */
function Help({ item: { what, problem } }: { item: PartState }) {
  const { refetch, isFetching } = useSuspenseQuery(adminQueries.status)
  if (what === 'mail' && problem === 'failing') return <TestMail />
  if (what === 'jobs' && problem !== 'unreadable')
    return (
      <Link to="/admin/$page" params={{ page: 'jobs' }} className={buttonLooks.normal}>
        <FormattedMessage id="admin.state.see_jobs" />
      </Link>
    )
  return (
    <Button working={isFetching} onClick={() => void refetch()}>
      <FormattedMessage id="admin.state.look_again" />
    </Button>
  )
}

function Line({ item: { what, at, bytes, of, count, detail } }: { item: PartState }) {
  const size = useSize()
  const values = { detail, count, free: size(bytes), size: size(of), when: at && <Moment at={at} />, day: at && <FormattedDate value={at} dateStyle="long" /> }
  const id = (what === 'mail' || what === 'certificate') && !at ? (`admin.state.${what}.ok.none` as const) : (`admin.state.${what}.ok` as const)
  return (
    <li className={lineClass} data-right={what}>
      <span className={partClass}>
        <FormattedMessage id="admin.state.part" values={{ what }} />
      </span>
      <span className="min-w-[10rem] flex-1 wrap-anywhere text-muted">
        <FormattedMessage id={id} values={values} />
      </span>
      {what === 'mail' && <TestMail />}
    </li>
  )
}

function TestMail() {
  const client = useQueryClient()
  const { email } = useSuspenseQuery(queries.me).data
  const send = useChange({
    mutationFn: () => ask('POST /admin/test-mail'),
    onSuccess: () => {
      say(<FormattedMessage id="admin.state.test_mail.sent" values={{ address: email }} />)
      // By then the mail server has mostly taken or refused it.
      for (const seconds of [3, 10]) setTimeout(() => void client.invalidateQueries({ queryKey: adminQueries.status.queryKey }), seconds * 1000)
    },
    onError: fault => complain(<Reason fault={fault} changing />),
  })
  return (
    <Button working={send.isPending} onClick={() => send.mutate()}>
      <FormattedMessage id="admin.state.test_mail" />
    </Button>
  )
}
