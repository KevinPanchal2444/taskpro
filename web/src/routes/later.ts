import { lazyRouteComponent } from '@tanstack/react-router'
import { RequestFault } from '../api/request'

const notLoaded = (): never => {
  throw new RequestFault('not_loaded')
}

/**
 * A page that is loaded when it is opened. If that fails, the router would load the whole page again by itself, and what is
 * typed would be lost. With a fault of our own it does not, and the person decides.
 */
export const later = <Page extends Record<string, unknown>, Name extends keyof Page & string>(load: () => Promise<Page>, name: Name) =>
  lazyRouteComponent(() => load().catch(notLoaded), name)
