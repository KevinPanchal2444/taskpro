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
  <ul className="flex flex-wrap gap-2">
    {all.map(([category, colour, name]) => (
      <li key={category} className="inline-flex items-center gap-1 whitespace-nowrap">
        <StatusBox category={category} colour={colour} />
        {name}
      </li>
    ))}
  </ul>
)
