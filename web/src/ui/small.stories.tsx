import { TextField } from './fields'
import { Face, MarginPart, PriorityMark, SwatchLabel } from './small'

export default { title: 'Small parts' }

export const Person = () => (
  <p className="chosen">
    <Face name="Asha Rao" /> Asha Rao <Face name="Tom Becker" label="Tom Becker" />
  </p>
)
export const Priority = () => (
  <p className="chosen">
    <PriorityMark priority="high" />
    <PriorityMark priority="urgent" />
    <PriorityMark priority={null} />
  </p>
)
export const Swatches = () => (
  <p className="labels">
    {(['gray', 'blue', 'cyan', 'green', 'amber', 'red', 'pink', 'violet'] as const).map(colour => (
      <SwatchLabel key={colour} name={colour} colour={colour} />
    ))}
  </p>
)
export const Margin = () => (
  <>
    <MarginPart margin="Member">
      <li className="person">
        <Face name="Tom Becker" />
        <span>Tom Becker</span>
        <span className="address">tom@riverside.example</span>
      </li>
    </MarginPart>
    <MarginPart margin="Profile" as="div">
      <TextField label="Name" defaultValue="Asha Rao" />
    </MarginPart>
  </>
)
