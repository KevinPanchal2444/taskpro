import { Outlet } from '@tanstack/react-router'
import { AccountFrame } from '../features/account'

export const Account = () => (
  <AccountFrame>
    <Outlet />
  </AccountFrame>
)
