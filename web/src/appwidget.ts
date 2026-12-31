import { head, live, plain, ring, round, ticks, times } from './bits'
import { face } from './icons'
import { state } from './state'
import type { App, Metric, Widget } from './types'
import { Html, html } from './ui'

// Widgets for apps. The server says what values an app has, and these know how to show each type.

export const statsOf = (id: number) => live<Metric[]>(`/api/apps/${id}/stats`, 0.4)

export const count = (n: number) =>
  Math.abs(n) < 10000
    ? n.toLocaleString([], { maximumFractionDigits: Math.abs(n) < 10 ? 1 : 0 })
    : n.toLocaleString([], { notation: 'compact', maximumFractionDigits: 1 })
const scaled = (n: number, by: number, units: string[]): [string, string] => {
  let i = 0
  for (; Math.abs(n) >= by && i < units.length - 1; i++) n /= by
  return [n.toFixed(Math.abs(n) < 10 && i ? 1 : 0), units[i]!]
}
/** A value as it's written, and what goes after it. */
export function amount(n: number, unit = ''): [string, string] {
  if (unit === 'B' || unit === 'B/s')
    return scaled(
      n,
      1024,
      ['B', 'KB', 'MB', 'GB', 'TB', 'PB'].map(u => u + unit.slice(1)),
    )
  if (unit === 'b/s') return scaled(n, 1000, ['bps', 'Kbps', 'Mbps', 'Gbps'])
  if (unit === 's')
    return n >= 172800 ? [count(Math.floor(n / 86400)), 'days'] : n >= 3600 ? [count(n / 3600), 'h'] : n >= 60 ? [count(n / 60), 'min'] : [count(n), 's']
  if (unit === '%') return [String(Math.round(n)), '%']
  return [count(n), unit]
}
export const written = (n: number, unit = '') => {
  const [a, b] = amount(n, unit)
  return a + (b === '%' || b === '°' ? b : b && ' ' + b)
}
/** One line for a value of any type. */
export const brief = (m: Metric) =>
  m.type === 'list'
    ? m.items?.length
      ? m.items.map(i => i.name).join(', ')
      : 'None'
    : m.type === 'text'
      ? m.text!
      : written(m.value ?? 0, m.unit) + (m.of ? ` of ${count(m.of)}` : '')

export const shareOf = (m: Metric) => (m.type !== 'number' ? undefined : m.unit === '%' ? (m.value ?? 0) / 100 : m.of ? (m.value ?? 0) / m.of : undefined)

/** What there is to choose from: an overview, then each value on its own, in the ways that suit it. */
export function appChoices(l: Metric[], size: Widget['size']): { stat?: string; style: string; name: string }[] {
  const small = size === 'small',
    out: { stat?: string; style: string; name: string }[] = [{ style: '', name: 'Overview' }]
  for (const m of l) {
    const add = (style = '', name = m.name) => out.push({ stat: m.id, style, name })
    if (m.type === 'number' && shareOf(m) !== undefined) {
      add()
      if (small) add('ring')
    } else if (m.type !== 'number' || small) add()
    if (m.type === 'series') add('line')
  }
  return out
}

const huge = (m: Metric) => {
  const [n, u] = amount(m.value ?? 0, m.unit),
    long = n.length + u.length / 2
  return html`<div class="huge ${long > 6 ? 'n7' : long > 4 && 'n5'}">${n}<small>${m.of ? '/' + count(m.of) : u}</small></div>`
}
/** At most this many bars, each the mean of what it covers. */
export const fewer = (l: number[], n: number) => {
  if (l.length <= n) return l
  return times(n, i => {
    const part = l.slice(Math.floor((i * l.length) / n), Math.floor(((i + 1) * l.length) / n))
    return part.reduce((a, b) => a + b, 0) / part.length
  })
}
const graph = (m: Metric, bars: number, tall = false) => {
  const l = fewer(m.points ?? [], bars),
    top = m.unit === '%' ? Math.max(10, ...l) : Math.max(1e-9, ...l)
  return html`<div class="graph ${tall && 'tall'}">${l.map(n => html`<i style="height:${Math.max(4, (n / top) * 100).toFixed(1)}%"></i>`)}</div>`
}
const curve = (m: Metric) => {
  const l = fewer(m.points ?? [], 40),
    top = Math.max(1e-9, ...l) * 1.08,
    line = l.map((n, i) => `${i ? 'L' : 'M'}${((i / (l.length - 1)) * 200).toFixed(1)} ${(98 - (n / top) * 94).toFixed(1)}`).join('')
  return html`<svg class="curve" viewBox="0 0 200 100" preserveAspectRatio="none" aria-hidden="true"><path class="under" d="${line}V100H0Z"/><path class="line" d="${line}"/></svg>`
}
const playing = (m: Metric) => {
  const [p, ...more] = m.items!
  return html`<div class="playing"><span class="m">${p!.up === false ? 'Paused' : 'Now playing'}${more.length > 0 && `, +${more.length}`}</span><b class="t two2">${p!.name}</b>${p!.text && html`<span class="m cut">${p!.text}</span>`}${p!.value !== undefined && html`<div class="bar"><i style="width:${p!.value}%"></i></div>`}</div>`
}

function overview(a: App, l: Metric[], small: boolean): Html {
  const numbers = l.filter(m => m.type === 'number'),
    shares = numbers.filter(m => m.unit === '%'),
    now = l.find(m => m.id === 'playing' && m.items?.length),
    over = l.find(m => m.type === 'series'),
    [first, second] = numbers,
    long = a.name.length > 8, // no room for anything beside it
    title = (right: Html | string = '') => html`<div class="top"><span class="who">${face(a, true)}<b>${a.name}</b></span><span class="m">${right}</span></div>`
  if (now) return html`${title()}${playing(now)}`
  if (!first) return l[0] ? one(a, l[0], '', small) : html`${title()}<span class="m end">No values yet</span>`
  if (small)
    return html`${title(shares.includes(first) && !long ? first.name : '')}${huge(first)}${shares.includes(first) ? html`${long ? html`<span class="m">${first.name}</span>` : second && html`<span class="m">${written(second.value ?? 0, second.unit)} ${second.name.toLowerCase()}</span>`}${ticks(28, (first.value ?? 0) / 100)}` : html`<b class="cut">${first.name}</b>${second && html`<span class="m cut">${brief(second)} ${second.name.toLowerCase()}</span>`}`}`
  if (shares.length > 2) {
    const guests = numbers.find(m => m.of)
    return html`${title(guests ? `${brief(guests)} running` : '')}<div class="meters">${shares.slice(0, 3).map(m => html`<div class="meter"><span class="m">${m.name}</span><b class="big">${written(m.value ?? 0, '%')}</b>${ticks(16, (m.value ?? 0) / 100)}</div>`)}</div>`
  }
  if (over) return html`${title(second && `${brief(second)} ${second.name.toLowerCase()}`)}${huge(first)}<span class="m">${first.name}</span>${graph(over, 48)}`
  return html`${title()}<div class="stats">${numbers.slice(0, 4).map(m => {
    const [n, u] = amount(m.value ?? 0, m.unit)
    return html`<div><b class="value">${n}<small>${u}</small></b><span class="m two2">${m.name}</span></div>`
  })}</div>`
}

function one(a: App, m: Metric, style: string, small: boolean): Html {
  const top = html`<div class="top"><b class="t cut">${m.name}</b>${face(a, true)}</div>`,
    share = shareOf(m)
  if (m.type === 'text') return html`${top}<div class="words">${m.text}</div>`
  if (m.type === 'series')
    return html`${top}<b class="value">${amount(m.value ?? 0, m.unit)[0]}<small>${amount(m.value ?? 0, m.unit)[1]}</small></b>${style === 'line' ? curve(m) : graph(m, small ? 20 : 44, true)}`
  if (m.type === 'list') {
    const l = m.items ?? [],
      most = m.unit === '%' ? 100 : Math.max(1e-9, ...l.map(i => i.value ?? 0))
    if (!l.length) return html`${top}<span class="m end">None</span>`
    return html`${top}<div class="items">${l.slice(0, 4).map(i => html`<div>${i.up !== undefined && html`<i class="led ${!i.up && (m.id === 'playing' ? 'idle' : 'bad')}"></i>`}<b class="cut">${i.name}</b>${!small && i.value !== undefined && m.unit !== '°' && html`<div class="bar"><i style="width:${Math.min(100, (i.value / most) * 100).toFixed(1)}%"></i></div>`}<span class="m cut">${i.value !== undefined ? written(i.value, m.unit) : i.text}</span></div>`)}</div>`
  }
  if (style === 'ring' && share !== undefined)
    return html`${round(html`${ring(40, share, 9, 'r1')}<text x="50" y="52" class="mid">${m.of ? `${count(m.value ?? 0)}/${count(m.of)}` : written(m.value ?? 0, m.unit)}</text><text x="50" y="62" class="dim">${m.name.length > 14 ? m.name.slice(0, 13) + '…' : m.name}</text>`, `${m.name}: ${brief(m)}`)}`
  return html`${top}${huge(m)}${share !== undefined && ticks(small ? 28 : 56, share)}`
}

export function app(w: Widget): [Html, string] {
  const a = state.apps.find(a => a.id === w.app)
  if (!a?.data) return [plain(a?.name ?? 'App', a ? 'Not connected' : 'Not available'), '']
  const { got, failed } = statsOf(a.id),
    small = w.size === 'small'
  if (!got) return [plain(a.name, failed ? "Couldn't get data" : 'Loading'), a.data]
  if (!w.stat) return [overview(a, got, small), a.data]
  const m = got.find(m => m.id === w.stat)
  return [m ? one(a, m, w.style ?? '', small) : html`${head(a.name)}<span class="m end">Not available</span>`, a.data]
}
