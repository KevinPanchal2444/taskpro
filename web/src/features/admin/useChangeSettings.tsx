import { useQueryClient } from '@tanstack/react-query'
import { FormattedMessage } from 'react-intl'
import { ask } from '../../api/ask'
import type { InstanceSettingsBody } from '../../api/gen/types'
import { queries } from '../../api/queries'
import { useChange } from '../../api/useChange'
import { say } from '../../ui/messages'
import { adminQueries } from './queries'

type Changed = Partial<Omit<InstanceSettingsBody, 'people_without_provider' | 'people_without_second_step'>>

/** Saves what was changed of the settings of the installation. */
export function useChangeSettings() {
  const client = useQueryClient()
  return useChange({
    mutationFn: (body: Changed) => ask('PATCH /admin/settings', { body }),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: adminQueries.settings.queryKey })
      void client.invalidateQueries({ queryKey: queries.about.queryKey })
      void client.invalidateQueries({ queryKey: queries.me.queryKey, exact: true })
      say(<FormattedMessage id="admin.settings.saved" />)
    },
  })
}

/** What was typed in a field for a whole number. Anything else goes to the server as it is not a number, which then says what it expects. */
export const wholeNumber = (typed: string) => (/^\s*\d{1,6}\s*$/.test(typed) ? Number(typed) : 0)
