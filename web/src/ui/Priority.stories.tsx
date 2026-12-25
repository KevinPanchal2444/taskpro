import { PriorityMark } from './Priority'

export default { title: 'Priority' }

export const All = () => (
  <p className="flex flex-wrap gap-2">
    {[0, 1, 2, 3, 4].map(priority => (
      <PriorityMark key={priority} priority={priority} />
    ))}
  </p>
)
