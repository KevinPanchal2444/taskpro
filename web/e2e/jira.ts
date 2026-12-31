import { readFileSync } from 'node:fs'
import { createServer } from 'node:http'
import type { AddressInfo } from 'node:net'

type Issue = { id: string; key: string }
const answers = JSON.parse(readFileSync(new URL('../../testdata/jira/answers.json', import.meta.url), 'utf8')) as Record<string, unknown> & { statuses: Record<string, unknown>; comments: Record<string, unknown[]>; issues: Issue[] }
export const token = 'a-token-of-ann'

/** A small Jira. The tests of the server have one that is stricter, slower and has faults. */
export async function pretendJira() {
  const server = createServer((request, response) => {
    let body = ''
    request.on('data', part => (body += String(part)))
    request.on('end', () => {
      const path = request.url!.replace('/rest/api/2/', '').replace(/\?.*/, '')
      const [, project] = /^project\/(\w+)\/statuses$/.exec(path) ?? []
      const [, commented] = /^issue\/(\d+)\/comment$/.exec(path) ?? []
      let answer: unknown = project ? answers.statuses[project] : answers[path]
      const [, one] = /^project\/(\w+)$/.exec(path) ?? []
      if (one) answer = (answers.project as { key: string }[]).find(p => p.key === one)
      if (commented) answer = { total: answers.comments[commented]!.length, comments: answers.comments[commented]!.slice(1) }
      if (path === 'search') {
        const { jql, startAt } = JSON.parse(body) as { jql: string; startAt: number }
        const [, key] = /^project = "(\w+)"/.exec(jql) ?? []
        const found = answers.issues.filter(i => (key ? i.key.startsWith(`${key}-`) : jql.includes(i.id)))
        answer = { total: found.length, issues: found.slice(startAt) }
      }
      response.statusCode = request.headers.authorization !== `Bearer ${token}` ? 401 : answer ? 200 : 404
      response.setHeader('Content-Type', 'application/json')
      response.end(JSON.stringify(answer ?? {}))
    })
  })
  await new Promise<void>(done => server.listen(0, '127.0.0.1', done))
  return { address: `http://127.0.0.1:${(server.address() as AddressInfo).port}`, stop: () => server.close() }
}
