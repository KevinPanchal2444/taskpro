import { createStore } from '../ui/store'

const secret = createStore('')

/**
 * Mailed links carry a secret after #. It leaves the address at once and lives only here, so that no history, title or
 * other server ever has it. main.tsx loads this file before the router, which would remember the whole address.
 */
function take() {
  if (!location.hash || !/^\/(setup|reset|confirm-email|stop-email-change|invite)\/?$/.test(location.pathname)) return
  const found = location.hash.slice(1)
  history.replaceState(history.state, '', location.pathname + location.search)
  secret.set(() => found)
}
take()
addEventListener('hashchange', take) // Another link opened in the same tab loads no new page.

/** The secret of the link that led here, or nothing. */
export const useLink = secret.use
