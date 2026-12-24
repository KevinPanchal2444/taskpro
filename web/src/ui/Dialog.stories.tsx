import { useState } from 'react'
import { userEvent, within } from 'storybook/test'
import { Button } from './Button'
import { Dialog, endsClass } from './Dialog'

function Example({ wide }: { wide?: boolean }) {
  const [open, setOpen] = useState(false)
  const close = () => setOpen(false)
  return (
    <>
      <Button onClick={() => setOpen(true)}>Remove Tom</Button>
      <Dialog title="Remove Tom Becker?" open={open} onClose={close} wide={wide}>
        <p className="mt-3">He loses access at once. His tasks and comments stay.</p>
        <div className={endsClass}>
          <Button onClick={close}>Keep Tom</Button>
          <Button kind="delete" onClick={close}>
            Remove Tom
          </Button>
        </div>
      </Dialog>
    </>
  )
}

const play = ({ canvasElement }: { canvasElement: HTMLElement }) => userEvent.click(within(canvasElement).getByRole('button'))

export default { title: 'Dialog', component: Example }
export const Closed = {}
export const Open = { play }
export const Wide = { args: { wide: true }, play }
