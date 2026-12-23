import { addDays, today } from '../features/tasks/dates'
import { createStore } from '../ui/store'

export const roles = {
  owner: { name: 'Owner', may: 'Everything, also deleting the workspace and naming other owners.' },
  admin: { name: 'Admin', may: 'Runs the workspace: people, projects, settings.' },
  member: { name: 'Member', may: 'Works in every project that is open to the workspace.' },
  guest: { name: 'Guest', may: 'Somebody from outside. Sees only the projects they are added to.' },
}
export type Role = keyof typeof roles
export type Person = { name: string; address: string; role: Role; since: string }
export type Invitation = { address: string; role: Role; ends: string }

export const people = createStore<Person[]>([
  { name: 'Ines Duarte', address: 'ines@riverside.example', role: 'owner', since: 'Since March 2021' },
  { name: 'Asha Rao', address: 'asha@riverside.example', role: 'admin', since: 'Since June 2022' },
  { name: 'Tom Becker', address: 'tom@riverside.example', role: 'member', since: 'Since June 2022' },
  { name: 'Lena Novak', address: 'lena@riverside.example', role: 'member', since: 'Since January 2024' },
  { name: 'Samuel Okoye', address: 'samuel@riverside.example', role: 'member', since: 'Since May 2025' },
  { name: 'Piotr Zieliński', address: 'piotr@fire-doors.example', role: 'guest', since: 'Sees Operations only' },
])
export const invitations = createStore<Invitation[]>([{ address: 'mara@riverside.example', role: 'member', ends: addDays(today(), 4) }])
