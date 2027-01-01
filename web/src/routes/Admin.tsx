import { Outlet } from '@tanstack/react-router'
import { AdminFrame } from '../features/admin'

export const Admin = () => (
  <AdminFrame>
    <Outlet />
  </AdminFrame>
)
