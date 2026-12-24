import { Icon } from './Icon'

export default { title: 'Icon' }

const names = Object.keys(import.meta.glob('../../../design/icons/*.svg')).map(file => file.slice(file.lastIndexOf('/') + 1, -4))

export const All = () => (
  <ul className="chosen">
    {names.map(name => (
      <li key={name} className="with-icon">
        <Icon name={name} />
        {name}
      </li>
    ))}
  </ul>
)
