import { StatusBox } from './StatusBox'

export default { title: 'StatusBox' }

const all = [
  ['backlog', 'gray', 'Ideas'],
  ['todo', 'gray', 'To do'],
  ['in_progress', 'blue', 'In progress'],
  ['done', 'green', 'Done'],
  ['cancelled', 'red', 'Not needed'],
] as const

export const AllCategories = () => (
  <ul className="chosen">
    {all.map(([category, colour, name]) => (
      <li key={category} className="with-icon">
        <StatusBox category={category} colour={colour} />
        {name}
      </li>
    ))}
  </ul>
)
