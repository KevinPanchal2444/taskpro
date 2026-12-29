import { FormattedMessage } from 'react-intl'
import { Button } from '../../ui/Button'
import { Moment } from '../../ui/Moment'
import type { Draft } from './drafts'

/** Somebody comes back to a text that they began and did not send. */
export const Saved = ({ draft, onContinue, onDiscard }: { draft: Draft; onContinue: () => void; onDiscard: () => void }) => (
  <div className="my-2 flex flex-wrap items-center gap-2 rounded-card bg-marker/34 px-3 py-2">
    <span className="me-auto">
      <FormattedMessage id="draft.saved" values={{ at: <Moment at={draft.at} /> }} />
    </span>
    <Button onClick={onContinue}>
      <FormattedMessage id="draft.continue" />
    </Button>
    <Button onClick={onDiscard}>
      <FormattedMessage id="draft.discard" />
    </Button>
  </div>
)
