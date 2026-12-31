import { MarginPart } from '../../ui/small'
import { Entry } from './Navigation'
import { Frame } from './Frame'
import { HeadButton, PageHead } from './PageHead'

export default { title: 'Frame', parameters: { page: true } }

export const WithPage = () => (
  <div className="flex h-dvh flex-col">
    <Frame
      place="Riverside depot"
      entries={
        <>
          <Entry icon="check-square" name="My work" to="/" />
          <Entry icon="tray" name="Inbox" count="3" label="Inbox, 3 unread" to="/" />
          <Entry icon="users-three" name="People" to="." />
        </>
      }
    >
      <PageHead title="People" person="Asha Rao">
        <HeadButton>Invite people</HeadButton>
      </PageHead>
      <MarginPart margin="Member">
        <li>Tom Becker</li>
      </MarginPart>
    </Frame>
  </div>
)
