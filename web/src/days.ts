import { beside, dayKey, fill, firstDay, head, midnight, narrow, pct, ring, round, ticks, times } from './bits'
import { plural } from './data'
import { ball, dither } from './dither'
import type { Widget } from './types'
import { Html, html, raw } from './ui'

export const daysOf = (y: number) => Math.round((new Date(y + 1, 0, 1).getTime() - new Date(y, 0, 1).getTime()) / 86400000)
export const dayOf = (d: Date) => Math.round((midnight(d).getTime() - new Date(d.getFullYear(), 0, 1).getTime()) / 86400000)
const till = (i: number, n: number) => (i === n ? 'now' : i < n ? 'on' : '')

function monthGrid(now: Date) {
  const y = now.getFullYear(),
    m = now.getMonth(),
    first = firstDay(),
    skip = (new Date(y, m, 1).getDay() - first + 7) % 7
  return html`<div class="month"><b class="hot">${now.toLocaleDateString([], { month: 'long' })}</b>${times(7, i => html`<small>${narrow(first + i)}</small>`)}${times(new Date(y, m + 1, 0).getDate(), i => html`<span ${i + 1 === now.getDate() && raw('class="today" aria-current="date"')} ${i === 0 && raw(`style="grid-column:${skip + 1}"`)}>${i + 1}</span>`)}</div>`
}
export function calendar(w: Widget) {
  const now = new Date(),
    small = w.size === 'small',
    weekday = now.toLocaleDateString([], { weekday: 'long' }),
    month = now.toLocaleDateString([], { month: 'long' })
  if (w.style === 'month' && small) return monthGrid(now)
  if (w.style === 'week') {
    const back = (now.getDay() - firstDay() + 7) % 7
    return html`${head(html`<span class="hot">${weekday}</span>`, small ? '' : month)}<div class="week">${times(small ? 4 : 7, i => {
      const d = midnight(now, small ? i : i - back)
      return html`<div class="${d.getDate() === now.getDate() && 'now'}"><small>${narrow(d.getDay())}</small><b>${d.getDate()}</b></div>`
    })}</div>`
  }
  if (w.style === 'year') {
    const n = dayOf(now),
      all = daysOf(now.getFullYear())
    return html`${head(String(now.getFullYear()), small ? `Day ${n + 1}` : `Day ${n + 1} of ${all}`)}${fill(all, small ? 83 : 187, 70, i => till(i, n))}`
  }
  const left = html`<div class="col"><b class="t hot">${weekday}</b><div class="huge">${now.getDate()}</div><b class="t">${month}</b></div>`
  return small ? left : html`${left}${monthGrid(now)}`
}

export const dateOf = (s: string) => {
  const [y, m, d] = s.split('-').map(Number)
  return new Date(y!, m! - 1, d)
}
export function countdown(w: Widget): Html {
  const now = midnight(),
    then = dateOf(w.date || `${now.getFullYear() + 1}-01-01`),
    days = Math.round((then.getTime() - now.getTime()) / 86400000),
    n = Math.abs(days),
    small = w.size === 'small',
    title = w.text || (w.date ? 'Countdown' : 'New Year'),
    date = then.toLocaleDateString([], { month: 'short', day: 'numeric', ...(then.getFullYear() !== now.getFullYear() && !small && { year: 'numeric' }) }),
    left = days ? `${n === 1 ? 'day' : 'days'} ${days > 0 ? 'left' : 'ago'}` : '',
    share = countShare(w)
  if (w.style === 'dots' && days > 0)
    return html`${head(title, small ? String(days) : `${days.toLocaleString()} ${left}`)}${fill(Math.min(days, 730), small ? 83 : 187, 70, () => 'on')}`
  if (w.style === 'track')
    return html`${head(title, small ? '' : date)}<div class="track">${dissolve(share, small ? 44 : 104, 24)}</div><div class="top low"><b class="t">${days ? `${n.toLocaleString()} ${left}` : 'Today'}</b><span class="m">${small ? '' : pct(share)}</span></div>`
  const number = html`<div class="huge vast ${n > 999 ? 'n4' : n > 99 || !n ? 'n3' : ''}">${days ? n.toLocaleString() : 'Today'}</div>`
  if (w.style === 'sphere') return html`${head(title)}${number}<b class="t end">${left ? html`${left}` : ''}</b>${ball(56, 0.18 + share * 0.72)}`
  const wide = small ? 50 : 105
  // It rises from the bottom right as the day comes closer.
  return html`${head(title, small ? '' : date)}${number}${left ? html`<div class="top low"><b class="t">${left}</b>${small && html`<span class="m">${date}</span>`}</div>` : ''}${dither(wide, 50, (x, y) => (x / wide) * 0.5 + (y / 50) * 0.75 - 0.72 + share * 0.45, 'rise')}`
}
/** How much of the time from when it was added until its day has passed. */
export function countShare(w: Widget) {
  const now = midnight().getTime(),
    from = w.from ? dateOf(w.from).getTime() : now - 30 * 86400000,
    then = w.date ? dateOf(w.date).getTime() : now + 20 * 86400000
  return then <= now ? 1 : Math.max(0, Math.min(1, (now - from) / Math.max(1, then - from)))
}
/** Full up to a share, then coming apart. */
export const dissolve = (share: number, wide: number, high: number) => {
  const end = Math.max(share, 0.04) * wide,
    soft = share >= 1 ? 0.01 : Math.min(wide * 0.28, end)
  return dither(wide, high, x => (x < end - soft ? 1 : x < end ? (end - x) / soft : 0))
}

export function progress(w: Widget) {
  const now = new Date(),
    y = now.getFullYear(),
    m = now.getMonth(),
    d = now.getDate(),
    span = w.span || 'year',
    small = w.size === 'small'
  const [from, to, title] =
    span === 'year'
      ? [new Date(y, 0, 1), new Date(y + 1, 0, 1), String(y)]
      : span === 'month'
        ? [new Date(y, m, 1), new Date(y, m + 1, 1), now.toLocaleDateString([], { month: 'long' })]
        : [new Date(y, m, d), new Date(y, m, d + 1), 'Today']
  const share = (now.getTime() - from.getTime()) / (to.getTime() - from.getTime()),
    hours = (to.getTime() - now.getTime()) / 3600000,
    left = span === 'day' ? `${Math.max(1, Math.round(hours))} hr left` : `${plural(Math.ceil(hours / 24), 'day')} left`,
    whole = Math.floor(share * 100)
  if (w.style === 'ring') {
    const face = round(
      html`${ring(42, share, 11, 'r1')}${small && html`<text class="mid" x="50" y="50.5">${whole}%</text><text class="dim" x="50" y="62">${title}</text>`}`,
      `${title} ${whole}%`,
    )
    return small
      ? face
      : beside(face, html`<b class="t">${title}</b>`, html`<div class="huge">${whole}<small>%</small></div>`, html`<span class="m">${left}</span>`)
  }
  if (w.style === 'dots') {
    const n = span === 'year' ? daysOf(y) : span === 'month' ? new Date(y, m + 1, 0).getDate() : 24
    return html`${head(title, small ? whole + '%' : left)}${fill(n, small ? 83 : 187, 70, i => till(i, Math.floor(share * n)))}`
  }
  return html`${head(title, small ? '' : left)}<div class="huge">${whole}<small>%</small></div>${ticks(span === 'day' ? 24 : small ? 22 : 48, share)}`
}
export const today = () => dayKey(new Date())
