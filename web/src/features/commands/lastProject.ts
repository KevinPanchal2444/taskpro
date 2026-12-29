const key = (workspace: string) => `taskpro-last-project-${workspace}`

/** The project in which somebody worked last, for a task that is created where no project is open. */
export function lastProject(workspace: string) {
  try {
    return localStorage.getItem(key(workspace))
  } catch {
    return null
  }
}

export function rememberProject(workspace: string, project: string) {
  try {
    localStorage.setItem(key(workspace), project)
  } catch {
    // Then the first project is offered.
  }
}
