// What other features may use.
export { isAddress, readAddresses } from './addresses'
export { People } from './People'
/** The dialog for invitations, also into a project. */
export const loadInvite = () => import('./Invite').then(m => m.Invite)
