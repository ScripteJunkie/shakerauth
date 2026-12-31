import { app } from './appwidget'
import { head, live, plain, times } from './bits'
import { clock } from './clocks'
import { calendar, countdown, progress } from './days'
import { note, pet, timer, tracker } from './doing'
import { face } from './icons'
import { moon, weather } from './skies'
import { state } from './state'
import type { Widget } from './types'
import { Html, html } from './ui'

// What each widget looks like. Sizes in CSS follow the widget's height, so a preview is the same thing, smaller.

/** The faces each kind can have. The first is the one it has when none is chosen. */
export const styles: Record<Widget['kind'], [string, string][]> = {
  clock: [
    ['', 'Analog'],
    ['numerals', 'Numerals'],
    ['digital', 'Digital'],
    ['flip', 'Flip'],
    ['lamps', 'Dots'],
    ['rings', 'Rings'],
    ['shapes', 'Shapes'],
    ['orbit', '24 hours'],
    ['words', 'Words'],
    ['world', 'World'],
  ],
  weather: [
    ['', 'Forecast'],
    ['simple', 'Simple'],
    ['hours', 'Hourly'],
    ['rain', 'Rain'],
    ['sun', 'Sun'],
    ['wind', 'Wind'],
  ],
  calendar: [
    ['', 'Today'],
    ['month', 'Month'],
    ['serif', 'Serif'],
    ['week', 'Week'],
    ['year', 'Year'],
  ],
  tracker: [
    ['', 'Bars'],
    ['rings', 'Rings'],
    ['heat', 'History'],
  ],
  timer: [
    ['', 'Bars'],
    ['ring', 'Ring'],
  ],
  note: [
    ['', 'Note'],
    ['serif', 'Serif'],
    ['list', 'Checklist'],
  ],
  countdown: [
    ['', 'Number'],
    ['sphere', 'Sphere'],
    ['dots', 'Dots'],
    ['track', 'Track'],
  ],
  progress: [
    ['', 'Bars'],
    ['ring', 'Ring'],
    ['dots', 'Dots'],
  ],
  status: [
    ['', 'Overview'],
    ['list', 'List'],
    ['speed', 'Response'],
  ],
  moon: [
    ['', 'Moon'],
    ['phases', 'Phases'],
    ['planets', 'Planets'],
    ['events', 'Events'],
  ],
  pet: [['', 'Cat']],
  app: [['', 'Overview']],
}

function status(w: Widget) {
  const { got, failed } = live<Record<string, number[]>>('/api/status', 1)
  if (!got) return plain('Status', failed ? "Couldn't check your apps" : 'Checking your apps')
  const l = state.apps.filter(a => got[a.id]).map(a => ({ a, ms: got[a.id]! })),
    down = l.filter(x => x.ms.at(-1)! < 0),
    first = [...down, ...l.filter(x => !down.includes(x))]
  const lamp = html`<div class="top"><b class="t">${down.length ? `${down.length} down` : 'All online'}</b><i class="led ${down.length && 'bad'}"></i></div>`
  if (!l.length) return plain('Status', 'No apps to check')
  if (w.style === 'list')
    return html`<div class="names ${w.size === 'medium' && 'twocol'}">${first.slice(0, w.size === 'small' ? 5 : 10).map(({ a, ms }) => html`<span>${face(a, true)}<b class="cut">${a.name}</b><i class="led ${ms.at(-1)! < 0 && 'bad'}"></i></span>`)}</div>`
  if (w.style === 'speed') {
    const n = w.size === 'small' ? 5 : 11,
      top = Math.max(50, ...l.map(x => x.ms.at(-1)!)),
      up = l.filter(x => x.ms.at(-1)! >= 0),
      mean = Math.round(up.reduce((t, x) => t + x.ms.at(-1)!, 0) / Math.max(1, up.length))
    return html`${head('Response', `${mean} ms`)}<div class="pours">${first.slice(0, n).map(({ a, ms }) => html`<div class="${ms.at(-1)! < 0 && 'bad'}" title="${a.name}"><span><i style="height:${ms.at(-1)! < 0 ? 100 : Math.max(6, (ms.at(-1)! / top) * 100)}%"></i></span>${face(a, true)}</div>`)}</div>`
  }
  if (w.size === 'small')
    return html`${lamp}<div class="huge">${l.length - down.length}<small>/${l.length}</small></div>
      <div class="cols">${first.slice(0, 6).map(
        ({ a, ms }) =>
          html`<div title="${a.name}">${times(4, i => {
            const v = ms.at(i - 4)
            return html`<i class="${v === undefined ? '' : v < 0 ? 'bad' : 'on'}"></i>`
          })}</div>`,
      )}</div>`
  return html`<div class="col">${lamp}<div class="huge">${l.length - down.length}<small>/${l.length}</small></div><span class="m">apps online</span></div>
    <div class="rows">${first.slice(0, 5).map(
      ({ a, ms }) =>
        html`<div>${face(a, true)}<b>${a.name}</b><span class="beat">${times(8, i => {
          const v = ms.at(i - 8)
          return html`<i class="${v === undefined ? '' : v < 0 ? 'bad' : 'on'}"></i>`
        })}</span><span class="m">${ms.at(-1)! < 0 ? 'Down' : ms.at(-1) + ' ms'}</span></div>`,
    )}</div>`
}

/** The inside of a widget, and a class for its look. */
export function draw(w: Widget): [Html, string] {
  if (w.kind === 'weather') return weather(w)
  if (w.kind === 'app') return app(w)
  return [{ clock, calendar, note, countdown, progress, status, moon, tracker, timer, pet }[w.kind](w), '']
}
