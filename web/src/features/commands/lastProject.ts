import { whoIsHere } from '../../api/ask'
import { keep, kept } from '../../api/kept'

const nameOf = (workspace: string) => `last-project:${workspace}`

/** The project in which somebody worked last, for a task that is created where no project is open. Without a memory the first one is offered. */
export const lastProject = (workspace: string) => kept(whoIsHere()!, nameOf(workspace))
export const rememberProject = (workspace: string, project: string) => keep(whoIsHere()!, nameOf(workspace), project)
