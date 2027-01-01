import '../i18n/account'
import { queryOptions, useQuery, useSuspenseQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { FormattedMessage, useIntl } from 'react-intl'
import { Area } from '../api/Area'
import { ask, startAnew } from '../api/ask'
import { fieldOf, Form, useFields } from '../api/Form'
import type { AcceptRequestBody, ShownInvitationBody } from '../api/gen/types'
import { useLink } from '../api/link'
import { queries } from '../api/queries'
import { RequestFault } from '../api/request'
import { NewPassword, WhyAgain } from '../features/account/fields'
import { SecondStep } from '../features/account/SecondStep'
import { SignOnButtons } from '../features/account/SignOn'
import { Button } from '../ui/Button'
import { PasswordField, TextField } from '../ui/fields'
import { Entrance, entranceTextClass, Result } from './Entrance'
import { NoLink } from './NoLink'

export function Invitation() {
  const token = useLink()
  const title = useIntl().formatMessage({ id: 'invitation.title' })
  if (!token)
    return (
      <Entrance title={title}>
        <NoLink />
      </Entrance>
    )
  return (
    <Entrance title={title}>
      <Area failed={<FormattedMessage id="invitation.failed" />}>
        <Shown key={token} token={token} />
      </Area>
    </Entrance>
  )
}

const shown = (token: string) =>
  queryOptions({
    queryKey: ['invitation', token],
    queryFn: async ({ signal }) => {
      try {
        return await ask('POST /invitations/show', { body: { token }, signal })
      } catch (e) {
        // Used, cancelled or too old: the server says it in a sentence, and trying again would not help.
        const ended = e instanceof RequestFault && e.fields.find(f => f.field === 'token')
        if (!ended) throw e
        return ended.message
      }
    },
    staleTime: Infinity, // Fetching it again would take the fields away if it was used in the meantime.
  })

function Shown({ token }: { token: string }) {
  const { data: i } = useSuspenseQuery(shown(token))
  const { data: about } = useQuery(queries.about)
  const [mailed, setMailed] = useState(false)
  const [otherChosen, setOtherChosen] = useState(false)
  const [missing, setMissing] = useState<{ needs: 'code' | 'set_up'; slug: string; joined: boolean }>()
  const [why, setWhy] = useState<string>()
  const accept = async (body: Omit<AcceptRequestBody, 'token'>) => {
    const { joined, slug, needs } = await ask('POST /invitations/accept', { body: { ...body, token } })
    if (needs !== 'nothing') return setMissing({ needs, slug, joined })
    if (!joined) return setMailed(true)
    // The page begins anew, because somebody else may be signed in now.
    await startAnew(`/w/${slug}`)
  }
  if (typeof i === 'string')
    return (
      <>
        <p className={`${entranceTextClass} mb-6`}>{i}</p>
        <a href="/">
          <FormattedMessage id="action.back_to_start" />
        </a>
      </>
    )
  if (missing)
    return (
      <SecondStep
        needs={missing.needs}
        // With a second step the password alone has not joined yet.
        onSignedIn={() => (missing.joined ? startAnew(`/w/${missing.slug}`) : accept({ account: 'signed_in', signed_in_as: i.email }))}
        onAgain={why => {
          // Who has joined has an account now, and the invitation is used.
          if (missing.joined) return void startAnew(`/sign-in?to=/w/${missing.slug}`)
          setMissing(undefined)
          setWhy(why)
        }}
      />
    )
  const isOther = i.signed_in_as !== null && i.signed_in_as !== i.email
  return (
    <>
      <Result>
        {mailed && (
          <p className={entranceTextClass}>
            <FormattedMessage id="invitation.mailed" values={{ address: <strong>{i.email}</strong> }} />
          </p>
        )}
      </Result>
      {!mailed && (
        <>
          <p className={entranceTextClass}>
            <FormattedMessage
              id="invitation.text"
              values={{ person: i.invited_by, workspace: <strong>{i.workspace}</strong>, role: i.role }}
            />
          </p>
          {i.signed_in_as !== null && !otherChosen ? (
            <SignedIn invitation={i} address={i.signed_in_as} isOther={isOther} onAccept={accept} onOther={() => setOtherChosen(true)} />
          ) : (
            // Whoever comes back from a provider is signed in, and sees the same invitation once more.
            <SignOnButtons providers={about?.providers ?? []} purpose="sign_in" to={`/invite#${token}`}>
              {why && <WhyAgain why={why} />}
              {about && !about.sign_in.includes('password') ? null : i.account_exists ? (
                <WithPassword address={i.email} onAccept={accept} />
              ) : i.confirm ? (
                <ByMail address={i.email} onAccept={accept} />
              ) : (
                <NewAccount address={i.email} onAccept={accept} />
              )}
            </SignOnButtons>
          )}
        </>
      )}
    </>
  )
}

type Accept = { onAccept: (body: Omit<AcceptRequestBody, 'token'>) => Promise<void> }

/** If the account that is signed in has another address, only the person knows which one is meant. */
function SignedIn({
  invitation,
  address,
  isOther,
  onAccept,
  onOther,
}: Accept & { invitation: ShownInvitationBody; address: string; isOther: boolean; onOther: () => void }) {
  const form = useFields({})
  return (
    <Form
      form={form}
      onSend={() => onAccept({ account: 'signed_in', signed_in_as: address })}
      action={<FormattedMessage id={isOther ? 'invitation.join_as' : 'invitation.join'} values={{ address, workspace: invitation.workspace }} />}
    >
      <p className={entranceTextClass}>
        <FormattedMessage id={isOther ? 'invitation.which' : 'invitation.signed_in'} values={{ address, invited: <strong>{invitation.email}</strong> }} />
      </p>
      {isOther && (
        <div className="mt-6 flex justify-end">
          <Button onClick={onOther}>
            <FormattedMessage id="invitation.use" values={{ address: invitation.email }} />
          </Button>
        </div>
      )}
    </Form>
  )
}

function WithPassword({ address, onAccept }: Accept & { address: string }) {
  const { formatMessage } = useIntl()
  const form = useFields({ password: '' })
  return (
    <>
      <Form form={form} onSend={({ password }) => onAccept({ account: 'password', password })} action={<FormattedMessage id="invitation.sign_in" />}>
        <TextField label={formatMessage({ id: 'field.address' })} autoComplete="username" readOnly value={address} />
        <PasswordField
          label={formatMessage({ id: 'field.password' })}
          autoComplete="current-password"
          {...fieldOf(form, 'password', formatMessage({ id: 'field.password.missing' }))}
        />
      </Form>
      <p className="mt-6">
        <a href="/forgot-password">
          <FormattedMessage id="sign_in.forgot" />
        </a>
      </p>
    </>
  )
}

function NewAccount({ address, onAccept }: Accept & { address: string }) {
  const { formatMessage } = useIntl()
  const form = useFields({ name: '', password: '' })
  return (
    <Form form={form} onSend={values => onAccept({ account: 'new', ...values })} action={<FormattedMessage id="invitation.new" />}>
      <TextField label={formatMessage({ id: 'field.address' })} autoComplete="username" readOnly value={address} />
      <TextField
        label={formatMessage({ id: 'field.name' })}
        help={formatMessage({ id: 'field.name.help' })}
        autoComplete="name"
        {...fieldOf(form, 'name', formatMessage({ id: 'field.name.missing' }))}
      />
      <NewPassword form={form} name="password" label={formatMessage({ id: 'field.password' })} />
    </Form>
  )
}

/** A copied link does not prove the address. The link in the mail does, and asks for name and password. */
function ByMail({ address, onAccept }: Accept & { address: string }) {
  const form = useFields({})
  return (
    <Form form={form} onSend={() => onAccept({ account: 'new' })} action={<FormattedMessage id="invitation.send" />}>
      <p className={entranceTextClass}>
        <FormattedMessage id="invitation.confirm" values={{ address: <strong>{address}</strong> }} />
      </p>
    </Form>
  )
}
