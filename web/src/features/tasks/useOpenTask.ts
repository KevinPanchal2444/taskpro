import { useNavigate, useSearch } from '@tanstack/react-router'

/** The task beside the page. It is part of the address, so that a link shows a colleague the same thing. */
export function useOpenTask() {
  const { task: open } = useSearch({ from: '/w/depot' })
  const navigate = useNavigate()
  const show = (key: string | undefined) => void navigate({ to: '.', search: old => ({ ...old, task: key }) })
  return { open, show }
}
