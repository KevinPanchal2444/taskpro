import { useMutation, type UseMutationOptions } from '@tanstack/react-query'

/** A change whose faults the caller shows, in a `Form` or with `onError`. Faults of a plain `useMutation` appear as a message. */
export const useChange = <Result, Sent = void>(options: UseMutationOptions<Result, Error, Sent>) =>
  useMutation({ ...options, meta: { ...options.meta, isTold: true } })
