import { TextField } from './fields'
import { Face, MarginPart, PriorityMark, SwatchLabel } from './small'

export default { title: 'Small parts' }

export const Person = () => (
  <p className="flex flex-wrap gap-2">
    <Face name="Asha Rao" /> Asha Rao <Face name="Tom Becker" label="Tom Becker" />
  </p>
)
export const Priority = () => (
  <p className="flex flex-wrap gap-2">
    <PriorityMark priority="high" />
    <PriorityMark priority="urgent" />
    <PriorityMark priority={null} />
  </p>
)
export const Swatches = () => (
  <p className="flex flex-wrap gap-x-[0.75rem] gap-y-[0.125rem]">
    {(['gray', 'blue', 'cyan', 'green', 'amber', 'red', 'pink', 'violet'] as const).map(colour => (
      <SwatchLabel key={colour} name={colour} colour={colour} />
    ))}
  </p>
)
export const Margin = () => (
  <>
    <MarginPart margin="Member">
      <li
        className="grid min-h-[3rem] grid-cols-[2rem_minmax(0,1fr)_minmax(0,1.2fr)_9.5rem_var(--control-list)] items-center gap-x-3 px-2 *:first:max-medium:size-[2rem] *:first:max-medium:row-[1/span_3] max-medium:grid-cols-[2.5rem_minmax(0,1fr)_3rem] max-medium:py-2 max-medium:ps-4 max-medium:pe-1"
        data-person-row
      >
        <Face name="Tom Becker" />
        <span className="truncate">Tom Becker</span>
        <span className="truncate text-muted max-medium:col-2">tom@riverside.example</span>
      </li>
    </MarginPart>
    <MarginPart margin="Profile" as="div">
      <TextField label="Name" defaultValue="Asha Rao" />
    </MarginPart>
  </>
)
