import { api } from './api'
import { listPage } from './parts'
import type { Event } from './types'
import { cap, device, html, when } from './ui'

export async function activity(view: HTMLElement) {
  listPage(view, {
    title: 'Activity',
    items: await api<Event[]>('GET', '/api/events'),
    search: 'Search activity',
    text: e => `${e.who} ${e.detail} ${e.method} ${device(e.agent)} ${e.ip}`,
    heads: ['Event', 'Person', 'Time', 'Result', 'Device', 'IP address'],
    cells: e => [
      html`<span class="two"><b>${e.detail}</b><small class="mut">${e.method}</small></span>`,
      e.who,
      html`<span class="mut" title="${new Date(e.at * 1000).toLocaleString()}">${cap(when(e.at))}</span>`,
      e.ok ? html`<span class="pill ok">Success</span>` : html`<span class="pill bad">Failed</span>`,
      html`<span class="mut">${e.agent ? device(e.agent) : 'Server'}</span>`,
      html`<span class="mut num">${e.ip}</span>`,
    ],
    filters: [
      ['All', () => true],
      ['Success', e => e.ok],
      ['Failed', e => !e.ok],
    ],
    none: ['No activity yet', 'Sign-ins and changes from the last 90 days appear here.'],
  })
}
