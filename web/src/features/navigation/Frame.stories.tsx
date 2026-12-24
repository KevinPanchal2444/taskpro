import { MarginPart } from '../../ui/small'
import { Entry } from './Navigation'
import { Frame } from './Frame'
import { PageHead } from './PageHead'

export default { title: 'Frame', parameters: { page: true } }

export const WithPage = () => (
  <div className="app">
    <Frame
      place="Riverside depot"
      entries={
        <>
          <Entry icon="check-square" name="My work" to="/" />
          <Entry icon="users-three" name="People" to="." />
        </>
      }
    >
      <PageHead title="People" person="Asha Rao">
        <button className="button main">Invite people</button>
      </PageHead>
      <MarginPart margin="Member">
        <li>Tom Becker</li>
      </MarginPart>
    </Frame>
  </div>
)
