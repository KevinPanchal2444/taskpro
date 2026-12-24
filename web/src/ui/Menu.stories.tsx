import { useState } from 'react'
import { userEvent, within } from 'storybook/test'
import { Button, IconButton } from './Button'
import { ChoiceMenu, Menu, MenuItem, MenuLine } from './Menu'

function Roles() {
  const [role, setRole] = useState('member')
  const choices = [
    { value: 'admin', text: 'Admin' },
    { value: 'member', text: 'Member', hint: '12' },
  ]
  return <ChoiceMenu name="Role" trigger={<Button>Role: {role}</Button>} choices={choices} chosen={role} onPick={setRole} />
}
const open = async ({ canvasElement }: { canvasElement: HTMLElement }) => {
  await userEvent.click(within(canvasElement).getByRole('button'))
  await within(canvasElement.ownerDocument.body).findByRole('menu')
}

// Radix hides the page behind an open menu from screen readers, and the focus cannot leave the menu.
const behindMenu = ['aria-hidden-focus']

export default { title: 'Menu', parameters: { axeOff: behindMenu } }
export const Closed = { render: Roles, parameters: { axeOff: [] } }
export const Choice = { render: Roles, play: open }
export const Actions = {
  render: () => (
    <Menu name="Tom Becker" trigger={<IconButton icon="dots-three" name="Change Tom Becker" />}>
      <MenuItem icon="user" onPick={() => {}}>
        Make admin
      </MenuItem>
      <MenuLine />
      <MenuItem icon="trash" danger onPick={() => {}}>
        Remove from workspace
      </MenuItem>
    </Menu>
  ),
  play: open,
}
