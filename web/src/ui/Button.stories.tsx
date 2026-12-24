import { userEvent, within } from 'storybook/test'
import { Button, IconButton } from './Button'

export default { title: 'Button' }

export const AllKinds = () => (
  <div className="flex flex-wrap gap-2">
    <Button kind="main" icon="plus">
      New task
    </Button>
    <Button>Cancel</Button>
    <Button kind="delete">Delete project</Button>
    <IconButton icon="x" name="Close" />
  </div>
)

export const Working = () => (
  <div className="flex flex-wrap gap-2">
    <Button kind="main" working>
      Create task
    </Button>
    <Button working>Send again</Button>
  </div>
)

/** Greyed out only where the reason stands beside it. */
export const NotPossible = () => (
  <div className="flex flex-wrap gap-2">
    <Button disabled>Send again</Button>
    <span className="text-small text-muted">Sent a minute ago</span>
  </div>
)

export const Focused = {
  render: () => <IconButton icon="link-simple" name="Copy link" />,
  play: async ({ canvasElement }: { canvasElement: HTMLElement }) => {
    await userEvent.tab()
    await within(canvasElement.ownerDocument.body).findByText('Copy link')
  },
}
