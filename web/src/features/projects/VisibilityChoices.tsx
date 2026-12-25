import type { ComponentProps } from 'react'
import { useIntl } from 'react-intl'
import type { WorkspaceBody } from '../../api/gen/types'
import { Choices } from '../../ui/fields'

/** Open to the workspace, or only for those who were added. */
export function VisibilityChoices({ workspace, ...field }: { workspace: WorkspaceBody } & Omit<ComponentProps<typeof Choices>, 'label' | 'choices'>) {
  const { formatMessage } = useIntl()
  return (
    <Choices
      label={formatMessage({ id: 'project.visibility' })}
      choices={(['workspace', 'private'] as const).map(value => ({
        value,
        name: formatMessage({ id: `project.visibility.${value}` }),
        help: formatMessage({ id: `project.visibility.${value}.help` }, { workspace: workspace.name }),
      }))}
      {...field}
    />
  )
}
