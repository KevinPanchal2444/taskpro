import { useState, type ComponentType } from 'react'
import { FormattedMessage } from 'react-intl'
import { Failed } from '../ui/Failed'
import { Area } from './Area'
import { Reason } from './Reason'
import { RequestFault } from './request'

const failed = <FormattedMessage id="fault.dialog" />

/**
 * A dialog whose script comes when somebody opens it for the first time, because it would take that of the page over the
 * limit. `load` belongs to the press that opens it. Not with `lazy`, which would remember for ever that it failed once.
 */
export function useDialog<Props extends object>(script: () => Promise<ComponentType<Props>>) {
  const [Dialog, setDialog] = useState<ComponentType<Props>>()
  const [state, setState] = useState<'' | 'loading' | 'failed'>('')
  const load = async () => {
    if (Dialog || state === 'loading') return
    setState('loading')
    try {
      const loaded = await script()
      setDialog(() => loaded)
      setState('')
    } catch {
      setState('failed')
    }
  }
  const show = (props: Props) => {
    if (state === 'failed')
      return (
        <Failed what={failed} onRetry={load}>
          <Reason fault={new RequestFault('not_loaded')} />
        </Failed>
      )
    return (
      Dialog && (
        <Area failed={failed} loading={null}>
          <Dialog {...props} />
        </Area>
      )
    )
  }
  return { isLoading: state === 'loading', load, show }
}
