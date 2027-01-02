import { Outlet, useParams } from '@tanstack/react-router'
import { AdminFrame } from '../features/admin'
import { Missing } from '../ui/Missing'
import { later } from './later'

export const Admin = () => (
  <AdminFrame>
    <Outlet />
  </AdminFrame>
)

const State = later(() => import('../features/admin/State'), 'State')
const Jobs = later(() => import('../features/admin/Jobs'), 'Jobs')
const Accounts = later(() => import('../features/admin/Accounts'), 'Accounts')
const SecurityLog = later(() => import('../features/admin/SecurityLog'), 'SecurityLog')
const Workspaces = later(() => import('../features/admin/Workspaces'), 'Workspaces')
const Providers = later(() => import('../features/admin/Providers'), 'Providers')
const Settings = later(() => import('../features/admin/Settings'), 'Settings')

const pages = new Map([
  ['state', <State />],
  ['jobs', <Jobs />],
  ['people', <Accounts />],
  ['security-log', <SecurityLog />],
  ['workspaces', <Workspaces />],
  ['sign-in', <Providers />],
  ['settings', <Settings />],
])

export const AdminPage = () => pages.get(useParams({ from: '/admin/$page' }).page) ?? <Missing />
