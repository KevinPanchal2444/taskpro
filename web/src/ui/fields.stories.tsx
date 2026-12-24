import { Choices, PasswordField, SelectField, TextArea, TextField, TickBox } from './fields'

export default { title: 'Fields' }

export const Text = () => (
  <>
    <TextField label="Name" />
    <TextField label="Address" type="email" help="Where invitations and new passwords are sent" placeholder="asha@riverside.example" />
    <TextField label="Address" wrong="Write an address such as asha@riverside.example" defaultValue="asha" />
    <TextField label="Name of the server" readOnly defaultValue="tasks.riverside.example" />
  </>
)
export const WithSuggestions = () => <TextField label="Time zone" suggestions={['Europe/Berlin', 'Europe/Sofia']} defaultValue="Europe/Sofia" />
export const SeveralLines = () => (
  <>
    <TextArea label="Mail addresses" help="Several with commas or on lines of their own" />
    <TextArea label="Mail addresses" wrong="Not an address: tom." defaultValue="tom" />
  </>
)
export const Password = () => (
  <>
    <PasswordField label="Password" autoComplete="current-password" />
    <PasswordField label="New password" help="At least 12 letters, digits or signs" autoComplete="new-password" />
    <PasswordField label="New password" wrong="Write at least 12 letters, digits or signs" autoComplete="new-password" />
  </>
)
export const Select = () => (
  <>
    <SelectField label="Language" defaultValue="en">
      <option value="en">English</option>
    </SelectField>
    <SelectField label="Language" wrong="Choose a language">
      <option value="">None</option>
    </SelectField>
  </>
)
export const Tick = () => (
  <>
    <TickBox label="Members may create projects" defaultChecked />
    <TickBox label="Members may invite guests" help="Guests see only the projects they are added to" />
  </>
)
export const Roles = () => (
  <Choices
    label="Role"
    name="role"
    chosen="member"
    choices={[
      { value: 'admin', name: 'Admin', help: 'Runs the workspace: people, projects, settings.' },
      { value: 'member', name: 'Member', help: 'Works in every project that is open to the workspace.' },
    ]}
  />
)
