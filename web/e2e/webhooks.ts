import { createHmac } from 'node:crypto'
import { createServer } from 'node:http'
import type { AddressInfo } from 'node:net'

export type Message = { type: string; genuine: (secret: string) => boolean; data: { task?: { title: string } } }

/** Another program that is told what happens. */
export async function receiver() {
  const messages: Message[] = []
  const state = { status: 204 }
  const server = createServer((request, response) => {
    let body = ''
    request.on('data', part => (body += String(part)))
    request.on('end', () => {
      const { 'webhook-id': id, 'webhook-timestamp': at, 'webhook-signature': signatures } = request.headers as Record<string, string>
      const genuine = (secret: string) =>
        signatures!.split(' ').includes(`v1,${createHmac('sha256', Buffer.from(secret.replace('whsec_', ''), 'base64')).update(`${id}.${at}.${body}`).digest('base64')}`)
      if (state.status < 300) messages.push({ ...(JSON.parse(body) as Message), genuine })
      response.statusCode = state.status
      response.end()
    })
  })
  await new Promise<void>(done => server.listen(0, '127.0.0.1', done))
  return { address: `http://127.0.0.1:${(server.address() as AddressInfo).port}/hook`, messages, state, stop: () => server.close() }
}
