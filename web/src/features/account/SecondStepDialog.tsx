import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { FormattedMessage } from 'react-intl'
import { ask } from '../../api/ask'
import { Form, useFields } from '../../api/Form'
import { queries } from '../../api/queries'
import { useChange } from '../../api/useChange'
import { Dialog } from '../../ui/Dialog'
import { say } from '../../ui/messages'
import { RecoveryCodes, SetUp } from './SecondStep'

export type What = 'on' | 'off' | 'codes'
type Props = { what: What; required: boolean; open: boolean; onClose: () => void }

const titles = { on: 'second_step.set_up', off: 'second_step.off.title', codes: 'second_step.codes.new' } as const

/** What somebody does with their second step on the page about the security of the account. */
export function SecondStepDialog({ what, required, open, onClose }: Props) {
  const client = useQueryClient()
  const back = () => document.querySelector<HTMLElement>('[data-second-step]')
  const changed = () => client.invalidateQueries({ queryKey: queries.secondStep.queryKey, exact: true })
  const close = () => {
    onClose()
    void changed() // also if somebody closes it while the recovery codes are shown
  }
  return (
    <Dialog title={<FormattedMessage id={titles[what]} />} open={open} onClose={close} returnTo={back}>
      {what === 'on' && (
        <SetUp
          begin={() => ask('POST /me/totp')}
          activate={async code => (await ask('POST /me/totp/activate', { body: { code } })).recovery_codes}
          onDone={() => {
            close()
            say(<FormattedMessage id="second_step.is_on" />)
          }}
          onCancel={close}
        />
      )}
      {what === 'off' && <SwitchOff required={required} onChanged={changed} onClose={onClose} />}
      {what === 'codes' && <NewCodes onClose={close} />}
    </Dialog>
  )
}

function SwitchOff({ required, onChanged, onClose }: { required: boolean; onChanged: () => Promise<unknown>; onClose: () => void }) {
  const form = useFields({})
  const remove = useChange({
    mutationFn: () => ask('DELETE /me/totp'),
    onSuccess: async () => {
      onClose()
      await onChanged()
      say(<FormattedMessage id="second_step.is_off" />)
    },
  })
  return (
    <Form form={form} onSend={() => remove.mutateAsync()} kind="delete" action={<FormattedMessage id="second_step.switch_off" />} onCancel={onClose}>
      <p className="mt-3">
        <FormattedMessage id={required ? 'second_step.off.required' : 'second_step.off.text'} />
      </p>
    </Form>
  )
}

function NewCodes({ onClose }: { onClose: () => void }) {
  const form = useFields({})
  const [codes, setCodes] = useState<string[]>()
  if (codes) return <RecoveryCodes codes={codes} onDone={onClose} />
  return (
    <Form
      form={form}
      onSend={async () => setCodes((await ask('POST /me/recovery-codes')).recovery_codes ?? undefined)}
      action={<FormattedMessage id="second_step.codes.make" />}
      onCancel={onClose}
    >
      <p className="mt-3">
        <FormattedMessage id="second_step.codes.new.text" />
      </p>
    </Form>
  )
}
