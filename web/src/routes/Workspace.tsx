import { Outlet, useParams } from '@tanstack/react-router'
import { Frame } from '../features/navigation'

/** The frame of every page of a workspace. Its name and the entries come with the first pages that need the server. */
export function Workspace() {
  const { slug } = useParams({ from: '/w/$slug' })
  return (
    <Frame place={slug} entries={null}>
      <Outlet />
    </Frame>
  )
}
