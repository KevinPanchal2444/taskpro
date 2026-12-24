import { Button } from './Button'
import { Empty } from './Empty'

export default { title: 'Empty' }

export const FirstTime = () => (
  <Empty text="Nobody else is here yet.">
    <Button>Invite people</Button>
  </Empty>
)
export const BecauseOfAFilter = () => (
  <Empty text="Nobody has this role.">
    <Button>Clear filter</Button>
  </Empty>
)
export const NothingToDo = () => <Empty text="No invitation is open." />
