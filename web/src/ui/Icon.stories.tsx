import { Icon } from './Icon'

export default { title: 'Icon' }

const names = Object.keys(import.meta.glob('../../../design/icons/*.svg')).map(file => file.slice(file.lastIndexOf('/') + 1, -4))

export const All = () => (
  <ul className="flex flex-wrap gap-2">
    {names.map(name => (
      <li key={name} className="inline-flex items-center gap-1 whitespace-nowrap">
        <Icon name={name} className="text-[0.9375rem]" />
        {name}
      </li>
    ))}
  </ul>
)
