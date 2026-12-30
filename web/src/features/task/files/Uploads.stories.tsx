import { createRef } from 'react'
import { RequestFault } from '../../../api/request'
import { Lines } from './Lines'
import type { Upload } from './store'

const line = (id: string, more: Partial<Upload>): Upload => ({
  id,
  place: '',
  workspace: '',
  project: '',
  most: 50e6,
  onCome: () => undefined,
  onEnd: () => undefined,
  file: new File(['x'], `${id}.jpg`),
  part: 0,
  state: 'waiting',
  ...more,
})
const large = new File([], 'All pictures of the depot from the inspection in autumn, unsorted.zip')
Object.defineProperty(large, 'size', { value: 81_300_000 })

export default { title: 'Uploads' }
export const All = () => (
  <Lines
    button={createRef()}
    lines={[
      line('Pump room', { state: 'running', part: 0.43 }),
      line('Waiting', {}),
      line('Lost', { state: 'failed', fault: new RequestFault('no_answer') }),
      line('Large', { state: 'failed', fault: new RequestFault('too_large'), file: large }),
    ]}
  />
)
