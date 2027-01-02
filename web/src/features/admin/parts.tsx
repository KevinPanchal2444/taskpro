import '../../i18n/admin'
import { useRouterState } from '@tanstack/react-router'
import { useEffect, useRef, useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Button } from '../../ui/Button'
import { TextField } from '../../ui/fields'
import { MarginPart } from '../../ui/small'
import { Head } from '../account'
import { View, Views } from '../navigation'

const together = {
  state: [
    ['state', 'admin.title.state'],
    ['jobs', 'admin.title.jobs'],
  ],
  people: [
    ['people', 'admin.title.people'],
    ['security-log', 'admin.title.security_log'],
  ],
} as const

/** The head of two pages that belong together. */
export function TwoHead({ of }: { of: keyof typeof together }) {
  const { formatMessage } = useIntl()
  const title = formatMessage({ id: together[of][0][1] })
  return (
    <Head title={title}>
      <Views name={title}>
        {together[of].map(([page, id]) => (
          <View key={id} to="/admin/$page" params={{ page }}>
            <FormattedMessage id={id} />
          </View>
        ))}
      </Views>
    </Head>
  )
}

type SearchProps = { label: string; q?: string; onChange: (q?: string) => void }

/** Another visit to the page, as with its link or by going back, can bring other words. A change of the words is no new visit. */
export function SearchField(props: SearchProps) {
  const visit = useRouterState({ select: s => s.resolvedLocation?.state.__TSR_index })
  return (
    <MarginPart margin={null} as="div">
      <div className="max-w-[27rem] px-2 max-medium:px-4">
        <Words key={visit} {...props} />
      </div>
    </MarginPart>
  )
}

/** Asks when somebody pauses, and not with every letter. */
function Words({ label, q = '', onChange }: SearchProps) {
  const [typed, setTyped] = useState(q)
  const pause = useRef<ReturnType<typeof setTimeout>>(undefined)
  useEffect(() => () => clearTimeout(pause.current), [])
  const type = (words: string) => {
    setTyped(words)
    clearTimeout(pause.current)
    pause.current = setTimeout(() => onChange(words.trim() || undefined), 250)
  }
  return <TextField type="search" autoComplete="off" maxLength={100} label={label} value={typed} onChange={e => type(e.target.value)} />
}

/** At the end of a list that comes in pages. */
export const More = ({ list: { hasNextPage, isFetchingNextPage, fetchNextPage } }: { list: { hasNextPage: boolean; isFetchingNextPage: boolean; fetchNextPage: () => unknown } }) =>
  hasNextPage && (
    <div className="px-2 pt-2 max-medium:px-4">
      <Button working={isFetchingNextPage} onClick={() => void fetchNextPage()}>
        <FormattedMessage id="admin.more" />
      </Button>
    </div>
  )
