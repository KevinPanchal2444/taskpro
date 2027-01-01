import { readFileSync, writeFileSync } from 'node:fs'

type Schema = {
  $ref?: string
  description?: string
  type?: string | string[]
  enum?: string[]
  items?: Schema
  anyOf?: Schema[]
  properties?: Record<string, Schema>
  required?: string[]
  additionalProperties?: Schema | boolean
}
type Content = { content?: Record<string, { schema: Schema }> }
type Operation = { parameters?: { name: string; in: 'path' | 'query'; schema: Schema }[]; requestBody?: Content; responses: Record<string, Content> }

const nameOf = (written: string) => written.replace(/[^A-Za-z0-9]+(.)/g, (_, letter: string) => letter.toUpperCase())

function typeOf(s: Schema, indent = ''): string {
  if (s.$ref) return nameOf(s.$ref.split('/').at(-1)!)
  if (s.anyOf) return s.anyOf.map(one => typeOf(one, indent)).join(' | ')
  const kinds = [s.type ?? 'unknown'].flat().map(kind => {
    if (kind === 'string' && s.enum) return s.enum.map(e => `'${e}'`).join(' | ')
    if (kind === 'integer') return 'number'
    if (kind === 'array') return `Array<${typeOf(s.items!, indent)}>`
    if (kind === 'object') return objectOf(s, indent)
    if (['string', 'boolean', 'number', 'null', 'unknown'].includes(kind)) return kind
    throw new Error(`api/openapi.json: makeTypes.ts does not know the type ${kind}`)
  })
  return kinds.join(' | ')
}

function objectOf(s: Schema, indent: string) {
  if (typeof s.additionalProperties === 'object') return `Record<string, ${typeOf(s.additionalProperties, indent)}>`
  const lines = Object.entries(s.properties ?? {}).map(([name, p]) => {
    const note = p.description ? `${indent}  /** ${p.description} */\n` : ''
    return `${note}${indent}  ${name}${s.required?.includes(name) ? '' : '?'}: ${typeOf(p, `${indent}  `)}\n`
  })
  return `{\n${lines.join('')}${indent}}`
}

function endpointOf({ parameters = [], requestBody, responses }: Operation) {
  const schema = (c?: Content) => Object.values(c?.content ?? {})[0]?.schema
  const from = (place: string) => parameters.filter(p => p.in === place).map(p => `${p.name}${place === 'query' ? '?' : ''}: ${typeOf(p.schema)}`)
  const answer = Object.entries(responses).find(([status]) => status.startsWith('2'))![1]
  const parts = [
    from('path').length && `path: { ${from('path').join('; ')} }`,
    from('query').length && `query?: { ${from('query').join('; ')} }`,
    requestBody && `body: ${requestBody.content!['application/octet-stream'] ? 'Blob' : typeOf(schema(requestBody)!)}`,
    `answer: ${schema(answer) ? typeOf(schema(answer)!) : 'undefined'}`,
  ]
  return `{ ${parts.filter(Boolean).join('; ')} }`
}

/** The types of everything that the server takes and answers. */
export function makeTypes() {
  const api = JSON.parse(readFileSync(new URL('../../../api/openapi.json', import.meta.url), 'utf8')) as {
    components: { schemas: Record<string, Schema> }
    paths: Record<string, Record<string, Operation>>
  }
  const schemas = Object.entries(api.components.schemas).map(([name, s]) => `export type ${nameOf(name)} = ${typeOf(s)}\n`)
  const endpoints = Object.entries(api.paths).flatMap(([path, methods]) =>
    // The web app does not call what only leads to another page.
    Object.entries(methods)
      .filter(([, o]) => !o.responses['303'])
      .map(([method, o]) => `  '${method.toUpperCase()} ${path.replace('/api/v1', '')}': ${endpointOf(o)}\n`),
  )
  return `// Made by makeTypes.ts from api/openapi.json. Do not edit.\n${schemas.join('')}\nexport type Endpoints = {\n${endpoints.join('')}}\n`
}

export const file = new URL('gen/types.ts', import.meta.url)

if (import.meta.main) writeFileSync(file, makeTypes())
