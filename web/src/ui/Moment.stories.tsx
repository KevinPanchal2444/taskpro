import { Day, Moment } from './Moment'

export default { title: 'Moment' }

const now = Date.now()
const moment = (away: number) => new Date(now + away * 86_400_000)

export const Days = () => (
  <ul>
    {[-1, 0, 1, 5, 400].map(away => (
      <li key={away}>
        <Day day={moment(away).toLocaleDateString('sv')} />
      </li>
    ))}
  </ul>
)
export const Times = () => (
  <ul>
    {[0, -3, -400].map(away => (
      <li key={away}>
        <Moment at={moment(away).toISOString()} />
      </li>
    ))}
  </ul>
)
