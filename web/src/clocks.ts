import { fine } from './digits'
import { beside, cycle, head, pad, ring, round, timeOf, times } from './bits'
import { skyRing } from './skies'
import type { Widget } from './types'
import { Html, html, raw } from './ui'

export const cityOf = (zone: string) => zone.split('/').pop()!.replaceAll('_', ' ')
export const worldly = ['America/New_York', 'Europe/London', 'Asia/Tokyo', 'Australia/Sydney']
/** What clocks there say now. */
export const there = (zone?: string) => (zone ? new Date(new Date().toLocaleString('en-US', { timeZone: zone })) : new Date())
export const ahead = (d: Date) => {
  const h = Math.round((d.getTime() - Date.now()) / 1800000) / 2
  return h ? `${Math.abs(h)} hr ${h > 0 ? 'ahead' : 'behind'}` : 'Same time'
}
/** The hour as this device writes it, minutes, and AM or PM if it uses them. */
const parts = (d: Date) => {
  const p = new Intl.DateTimeFormat([], { hour: 'numeric', minute: '2-digit', ...cycle() }).formatToParts(d),
    of = (t: string) => p.find(x => x.type === t)?.value ?? ''
  return { h: of('hour'), m: of('minute'), half: of('dayPeriod') }
}
const turn = (d: Date) => ({ h: ((d.getHours() % 12) + d.getMinutes() / 60) * 30, m: d.getMinutes() * 6 })
const sec = raw('<g class="sec"><path d="M50 58V10"/></g>')
const hand = (cls: string, to: number, angle: number) => html`<path class="${cls}" d="M50 50V${to}" transform="rotate(${angle} 50 50)"/>`
/** A point on a square with round corners, `i` twelfths of the way round. */
const onSquare = (i: number, r: number, corner = 0.92) => {
  const a = (i * Math.PI) / 6,
    k = (r / Math.max(Math.abs(Math.sin(a)), Math.abs(Math.cos(a)))) * (i % 3 ? corner : 1)
  return [50 + Math.sin(a) * k, 50 - Math.cos(a) * k] as const
}

type Face = (d: Date, w: Widget) => Html
const analog: Face = (d, w) => {
  const { h, m } = turn(d),
    // The words go on whichever side has more room.
    clear = (at: number) => Math.min(...[h, m].map(a => Math.abs(((a - at + 540) % 360) - 180))),
    y = clear(180) >= clear(0) ? 75 : 31
  return html`${times(60, i => html`<path class="${i % 5 ? 'min' : 'five'}" d="M50 3.5V${i % 5 ? 7 : 10.5}" transform="rotate(${i * 6} 50 50)"/>`)}
    ${w.size === 'small' && html`<text x="50" y="${y}">${w.zone ? html`<tspan class="hot">${cityOf(w.zone)}</tspan>` : html`<tspan class="hot">${d.toLocaleDateString([], { weekday: 'short' })}</tspan> ${d.getDate()}`}</text>`}
    ${hand('h', 27, h)}${hand('mi', 13, m)}${sec}<circle class="pin" cx="50" cy="50" r="2.4"/>`
}
const numerals: Face = d => {
  const { h, m } = turn(d)
  return html`${times(12, i => {
    const [x, y] = onSquare(i, 40)
    return html`<text class="num" x="${x.toFixed(1)}" y="${(y + 4.9).toFixed(1)}">${i || 12}</text>`
  })}${hand('h fat', 32, h)}${hand('mi fat', 20, m)}${sec}<circle class="pin" cx="50" cy="50" r="2.4"/>`
}
const wedge = (r: number, wide: number, angle: number, cls: string) => {
  const a = (wide / 2) * (Math.PI / 180)
  return html`<path class="${cls}" d="M50 50L${(50 - Math.sin(a) * r).toFixed(2)} ${(50 - Math.cos(a) * r).toFixed(2)}A${r} ${r} 0 0 1 ${(50 + Math.sin(a) * r).toFixed(2)} ${(50 - Math.cos(a) * r).toFixed(2)}Z" transform="rotate(${angle} 50 50)"/>`
}
const shapes: Face = d => {
  const { h, m } = turn(d)
  return html`<circle class="plate" cx="50" cy="50" r="46"/>${wedge(46, 34, m, 'wm')}${wedge(30, 62, h, 'wh')}<circle class="hub" cx="50" cy="50" r="5"/>`
}
const rings: Face = (d, w) => {
  const { h, m } = parts(d)
  return html`${ring(43, d.getMinutes() / 60, 8, 'r1')}${ring(32.5, ((d.getHours() % 12) + d.getMinutes() / 60) / 12, 8, 'r2')}${w.size === 'small' && html`<text class="mid" x="50" y="55.4">${h}:${m}</text>`}`
}
/** One turn a day: noon at the top, midnight at the bottom. */
const orbit: Face = (d, w) => {
  const { h, m } = parts(d),
    a = ((d.getHours() + d.getMinutes() / 60) / 24) * 360 + 180
  return html`${times(24, i => html`<path class="${i % 6 ? 'min' : 'five'}" d="M50 21V${i % 6 ? 23 : 26}" transform="rotate(${i * 15} 50 50)"/>`)}<circle class="knob" cx="50" cy="9.5" r="5" transform="rotate(${a} 50 50)"/>${w.size === 'small' && html`<text class="mid" x="50" y="55.4">${h}:${m}</text>`}`
}

/** A round face, with the time in words beside it when there's room. */
function dial(w: Widget, face: Face, extra: Html | string = '') {
  const d = there(w.zone),
    { h, m, half } = parts(d),
    drawn = html`${extra}${round(face(d, w), timeOf(d))}`
  if (w.size === 'small') return drawn
  return beside(
    drawn,
    html`<b class="t hot cut">${w.zone ? cityOf(w.zone) : d.toLocaleDateString([], { weekday: 'long' })}</b>`,
    html`<div class="huge">${h}:${m}</div>`,
    html`<span class="m cut">${half && half + ', '}${w.zone ? ahead(d) : d.toLocaleDateString([], { month: 'long', day: 'numeric' })}</span>`,
  )
}

function digital(w: Widget) {
  const d = there(w.zone),
    { h, m, half } = parts(d)
  if (w.size === 'small') return html`<div class="stack"><span>${pad(Number(h))}</span><span class="hot">${m}</span></div>`
  return html`${head(w.zone ? cityOf(w.zone) : d.toLocaleDateString([], { weekday: 'long' }), `${w.zone ? ahead(d) : d.toLocaleDateString([], { month: 'long', day: 'numeric' })}`)}
    <div class="huge vast">${h}:${m}${half && html`<small>${half}</small>`}</div><div class="hours">${times(24, i => html`<i class="${i === d.getHours() ? 'now' : i < d.getHours() ? 'on' : ''}"></i>`)}</div>`
}
const still = matchMedia('(prefers-reduced-motion: reduce)')
const flaps = (el: Element) => [...el.querySelectorAll('.flaps span')]
/** What the flaps say now. Call the result once they've changed, and those that did turn over. */
export function turning(el: Element) {
  const was = flaps(el).map(f => f.firstChild?.textContent ?? '')
  return () => {
    if (still.matches || document.hidden) return
    flaps(el).forEach((f, i) => {
      const now = f.textContent ?? '',
        old = was[i]
      if (old === undefined || old === now) return
      // The old lower half waits, the old upper half falls, and the new lower half lands on it.
      const [rest, fall, land] = (
        [
          ['lower', old],
          ['upper fall', old],
          ['lower land', now],
        ] as const
      ).map(([cls, text]) => {
        const leaf = document.createElement('i')
        leaf.className = 'leaf ' + cls
        leaf.textContent = text
        leaf.ariaHidden = 'true'
        return leaf
      })
      f.append(rest!, fall!, land!)
      land!.onanimationend = () => [rest!, fall!, land!].forEach(x => x.remove())
    })
  }
}
function flip(w: Widget) {
  const { h, m } = parts(there(w.zone))
  return html`<div class="flaps"><span>${w.size === 'small' ? pad(Number(h)) : h}</span><span>${m}</span></div>`
}

export const digits = ['75557', '26227', '71747', '71717', '55711', '74717', '74757', '71122', '75757', '75717']
/** The time as lamps in a grid, some of them lit. */
function matrix(w: Widget) {
  const { h, m } = parts(there(w.zone)),
    small = w.size === 'small',
    [W, H] = small ? [24, 24] : [53, 23]
  const on = new Set<number>(),
    write = (n: string, x: number, y: number) =>
      fine[small ? 2 : 3][Number(n)]!.split(' ').forEach((row, r) => [...row].forEach((v, c) => v === '#' && on.add((y + r) * W + x + c)))
  if (small) [...(pad(Number(h)) + m)].forEach((n, i) => write(n, i % 2 ? 13 : 5, i < 2 ? 1 : 13))
  else {
    const start = h.length > 1 ? 1 : 7 // a single-digit hour is centered too
    if (h.length > 1) write(h[0]!, start, 4)
    const x = h.length > 1 ? start + 12 : start
    write(h.at(-1)!, x, 4)
    ;[8, 13].forEach(y => times(9, i => on.add((y + Math.floor(i / 3)) * W + x + 12 + (i % 3))))
    write(m[0]!, x + 18, 4)
    write(m[1]!, x + 30, 4)
  }
  const lamps = (lit: boolean) => times(W * H, i => (on.has(i) === lit ? `M${(i % W) + 0.5} ${Math.floor(i / W) + 0.5}h0` : '')).join('')
  return html`<svg class="lamps" viewBox="0 0 ${W} ${H}" role="img" aria-label="${h}:${m}"><path d="${lamps(false)}"/><path class="on" d="${lamps(true)}"/></svg>`
}

const letters = [
  'ITLISASAMPM',
  'ACQUARTERDC',
  'TWENTYFIVEX',
  'HALFSTENFTO',
  'PASTERUNINE',
  'ONESIXTHREE',
  'FOURFIVETWO',
  'EIGHTELEVEN',
  'SEVENTWELVE',
  'TENSEOCLOCK',
]
const hoursIn: [number, number, number][] = [[8, 5, 11], [5, 0, 3], [6, 8, 11], [5, 6, 11], [6, 0, 4], [6, 4, 8], [5, 3, 6], [8, 0, 5], [7, 0, 5], [4, 7, 11], [9, 0, 3], [7, 5, 11]] // prettier-ignore
const spoken = ['twelve', 'one', 'two', 'three', 'four', 'five', 'six', 'seven', 'eight', 'nine', 'ten', 'eleven']
function words(w: Widget) {
  const d = there(w.zone),
    five = Math.round(d.getMinutes() / 5) % 12,
    over = d.getMinutes() > 57 ? 1 : 0,
    to = five > 6,
    hour = (d.getHours() + (to ? 1 : over)) % 12,
    n = to ? 12 - five : five
  if (w.size === 'medium') {
    const part = ['', 'five', 'ten', 'quarter', 'twenty', 'twenty-five', 'half'][n]!
    return html`<p class="say">${n ? html`<span>${part}</span> <span>${to ? 'to' : 'past'} ${spoken[hour]}</span>` : html`<span>${spoken[hour]}</span> <span>o’clock</span>`}</p>`
  }
  const lit: [number, number, number][] = [[0, 0, 2], [0, 3, 5], hoursIn[hour]!] // prettier-ignore
  if (!n) lit.push([9, 5, 11])
  else lit.push(to ? [3, 9, 11] : [4, 0, 4])
  if (n === 1 || n === 5) lit.push([2, 6, 10])
  if (n === 2) lit.push([3, 5, 8])
  if (n === 3) lit.push([1, 2, 9])
  if (n === 4 || n === 5) lit.push([2, 0, 6])
  if (n === 6) lit.push([3, 0, 4])
  return html`<div class="letters" role="img" aria-label="${timeOf(d)}">${letters.flatMap((row, y) => [...row].map((c, x) => html`<i class="${lit.some(([r, a, b]) => r === y && x >= a && x < b) && 'on'}">${c}</i>`))}</div>`
}

function world(w: Widget) {
  const small = w.size === 'small'
  return html`<div class="world">${(w.zones?.length ? w.zones : worldly).map(z => {
    const d = there(z),
      { h, m } = turn(d),
      day = d.getHours() >= 6 && d.getHours() < 18
    return html`<div class="${day ? 'light' : 'dark'}"><svg viewBox="0 0 100 100" aria-hidden="true"><circle class="plate" cx="50" cy="50" r="50"/>${times(12, i => html`<path class="min" d="M50 6V${i % 3 ? 11 : 16}" transform="rotate(${i * 30} 50 50)"/>`)}${hand('h', 26, h)}${hand('mi', 14, m)}</svg><b class="cut">${z ? cityOf(z) : 'Local'}</b>${!small && html`<span class="m">${timeOf(d)}</span>`}</div>`
  })}</div>`
}

export function clock(w: Widget): Html {
  switch (w.style) {
    case 'numerals':
      return dial(w, numerals)
    case 'digital':
      return digital(w)
    case 'flip':
      return flip(w)
    case 'lamps':
      return matrix(w)
    case 'rings':
      return dial(w, rings)
    case 'shapes':
      return dial(w, shapes)
    case 'orbit': {
      const sky = skyRing(w.zone)
      return dial(w, orbit, html`<div class="sky24" ${sky && html`style="background:${sky}"`}></div>`)
    }
    case 'words':
      return words(w)
    case 'world':
      return world(w)
  }
  return dial(w, analog)
}
