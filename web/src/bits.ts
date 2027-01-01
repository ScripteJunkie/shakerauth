import { api, Failure } from './api'
import { look } from './look'
import { Html, html, raw } from './ui'

// The parts widgets are made of.

/** Data from the server, asked for again when it's old. The last answer stays while a new one is on its way. */
interface Live<T> {
  at: number
  got?: T
  failed?: boolean
}
const kept = new Map<string, Live<unknown>>()
/** Asks again next time, after something about it changed. */
export const forget = (url: string) => kept.delete(url)
const listeners = new Set<() => void>()
export const changed = () => listeners.forEach(fn => fn())
/** Calls back whenever data arrives, until the function it returns is called. */
export const onData = (fn: () => void) => {
  listeners.add(fn)
  return () => void listeners.delete(fn)
}
export function live<T>(url: string, minutes: number): Live<T> {
  const had = kept.get(url) as Live<T> | undefined
  if (had && Date.now() - had.at < minutes * 60000) return had
  const now: Live<T> = { ...had, at: Date.now() }
  kept.set(url, now)
  api<T>('GET', url)
    .then(
      got => kept.set(url, { at: now.at, got }),
      // What they can no longer see doesn't stay.
      e => kept.set(url, e instanceof Failure && [403, 404].includes(e.status) ? { at: now.at, failed: true } : { ...now, failed: true }),
    )
    .then(changed)
  return now
}

/** Calls back as each minute starts, and when the page is looked at again. */
export function everyMinute(fn: () => void) {
  const next = () =>
    setTimeout(
      () => {
        fn()
        next()
      },
      60000 - (Date.now() % 60000) + 5,
    )
  next()
  document.addEventListener('visibilitychange', () => document.hidden || fn())
}

export const pct = (n: number) => Math.round(n * 100) + '%'
export const times = <T = Html | string>(n: number, f: (i: number) => T) => Array.from({ length: n }, (_, i) => f(i))
export const pad = (n: number) => String(n).padStart(2, '0')
/** A row of ticks, filled up to a share. */
export const ticks = (n: number, share: number) => html`<div class="ticks">${times(n, i => html`<i class="${i < Math.round(share * n) && 'on'}"></i>`)}</div>`
/** Something is missing, or on its way. */
export const plain = (title: string, text: string) => html`<b class="t">${title}</b><span class="m end">${text}</span>`
export const head = (left: Html | string, right: Html | string = '') => html`<div class="top"><b class="t cut">${left}</b><span class="m">${right}</span></div>`
/** A round face on the left and words on the right. */
export const beside = (face: Html, ...lines: (Html | string)[]) => html`<div class="half">${face}</div><div class="side">${lines}</div>`

/** Dots that fill a space of this shape, as large as they can be. */
export function fill(n: number, wide: number, high: number, cls: (i: number) => string) {
  let across = 1
  while (Math.ceil(n / across) * (wide / across) > high) across++
  const down = Math.ceil(n / across)
  return html`<svg class="fill" viewBox="0 0 ${across} ${down}" preserveAspectRatio="xMinYMin" aria-hidden="true">${times(n, i => html`<circle cx="${(i % across) + 0.5}" cy="${Math.floor(i / across) + 0.5}" r=".36" class="${cls(i)}"/>`)}</svg>`
}

/** Part of a ring, in a 100 by 100 drawing. */
export const ring = (r: number, share: number, width: number, cls = '') => {
  const all = 2 * Math.PI * r
  return html`<circle cx="50" cy="50" r="${r}" class="arc rest" stroke-width="${width}"/>${share > 0 && html`<circle cx="50" cy="50" r="${r}" class="arc ${cls}" stroke-width="${width}" stroke-dasharray="${(Math.min(1, share) * all).toFixed(2)} ${all.toFixed(2)}" transform="rotate(-90 50 50)"/>`}`
}
export const round = (inside: Html | Html[], label = '') =>
  html`<svg class="dial" viewBox="0 0 100 100" ${label ? raw('role="img"') : raw('aria-hidden="true"')} aria-label="${label}">${inside}</svg>`

const here = /-(US|BS|BZ|KY|LR|PW)\b/i.test(navigator.language),
  usa = () => (look.units ? look.units === 'f' : here)
export const deg = (c: number) => Math.round(usa() ? c * 1.8 + 32 : c) + '°'
export const speed = (kmh: number): [number, string] =>
  usa() || /-GB\b/i.test(navigator.language) ? [Math.round(kmh / 1.609), 'mph'] : [Math.round(kmh), 'km/h']
export const rainfall = (mm: number) => (usa() ? `${(mm / 25.4).toFixed(2)} in` : `${mm < 10 ? mm.toFixed(1) : Math.round(mm)} mm`)
/** What someone chose in Preferences, for anything that writes a time. */
export const cycle = (): Intl.DateTimeFormatOptions => (look.hours ? { hourCycle: look.hours === '12' ? 'h12' : 'h23' } : {})
/** 15 as "3 PM", or as "15" where that's how it's written. */
export const hourName = (h: number) => new Date(2023, 0, 1, h).toLocaleTimeString([], { hour: 'numeric', ...cycle() })
export const timeOf = (d: Date) => d.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit', ...cycle() })
export const dayKey = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
export const midnight = (d = new Date(), plus = 0) => new Date(d.getFullYear(), d.getMonth(), d.getDate() + plus)
export const firstDay = () => {
  const l = new Intl.Locale(navigator.language) as Intl.Locale & { getWeekInfo?: () => { firstDay: number }; weekInfo?: { firstDay: number } }
  return ((l.getWeekInfo?.() ?? l.weekInfo)?.firstDay ?? 7) % 7
}
export const narrow = (day: number) => new Date(2023, 0, 1 + day).toLocaleDateString([], { weekday: 'narrow' })
