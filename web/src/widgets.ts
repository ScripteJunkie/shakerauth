import { api, attempt, said } from './api'
import type { Choice } from './contextmenu'
import { dialog, foot } from './dialog'
import { appChoices, statsOf } from './appwidget'
import { everyMinute, onData, timeOf } from './bits'
import { citiesOf, cityName, there, turning, worldly } from './clocks'
import { datePicker } from './datepick'
import { today } from './days'
import { leftOf, lines } from './doing'
import { draw, styles } from './faces'
import { onSubmit } from './gate'
import { face } from './icons'
import { saveSlots } from './layout'
import { reorder } from './parts'
import { show } from './router'
import { locate, placeOf, spotOf } from './skies'
import { state } from './state'
import type { Forecast, Place, Slot, Widget } from './types'
import { $, $$, Html, err, html, ic, maybe, put, raw, toast } from './ui'

type Kind = Widget['kind']
const kinds: [Exclude<Kind, 'app'>, Parameters<typeof ic>[0], string][] = [
  ['clock', 'clock', 'Clock'],
  ['weather', 'cloudSun', 'Weather'],
  ['calendar', 'calendar', 'Calendar'],
  ['status', 'log', 'Status'],
  ['countdown', 'calendar', 'Countdown'],
  ['progress', 'progress', 'Progress'],
  ['note', 'note', 'Note'],
  ['tracker', 'goal', 'Tracker'],
  ['timer', 'timer', 'Timer'],
  ['moon', 'orbit', 'Astronomy'],
]
const swatches: [string, string][] = [
  ['', 'Default'],
  ['auto', 'Match wallpaper'],
  ['glass', 'Glass'],
  ['white', 'White'],
  ['black', 'Black'],
  ['red', 'Red'],
  ['orange', 'Orange'],
  ['yellow', 'Yellow'],
  ['green', 'Green'],
  ['blue', 'Blue'],
  ['purple', 'Purple'],
]
const appOf = (w: Widget) => state.apps.find(a => a.id === w.app)
/** What a widget is called in lists: its kind, and what it shows. */
export function describe(w: Widget): { icon: Html; name: string; detail: string } {
  if (w.kind === 'app') {
    const a = appOf(w)
    return { icon: a ? face(a, true) : html`<span class="itile">${ic('grid')}</span>`, name: a?.name ?? 'App', detail: a ? '' : 'Not available' }
  }
  const [, icon, name] = kinds.find(k => k[0] === w.kind)!
  if (w.kind === 'moon')
    return { icon: html`<span class="itile">${ic(icon)}</span>`, name: { planets: 'Planets', events: 'Events' }[w.style ?? ''] ?? 'Moon', detail: '' }
  const detail = {
    clock: w.style === 'world' ? 'World' : w.zone ? cityName(w) : 'Local time',
    weather: w.place ? placeOf(w) : '',
    note: (w.text ?? '').split('\n')[0]!,
    countdown: w.text ?? '',
    progress: { year: 'Year', month: 'Month', day: 'Day' }[w.span ?? 'year'],
    calendar: '',
    status: '',
    tracker: w.text ?? '',
    timer: w.text ?? '',
  }[w.kind]
  return { icon: html`<span class="itile">${ic(icon)}</span>`, name, detail }
}

/** Empty until refresh() fills it, so there is one place that draws. */
const box = (w: Widget) => html`<div class="wbox" data-widget="${JSON.stringify(w)}"></div>`
export const widgetTile = (w: Widget) =>
  html`<div class="tile widget ${w.size}" tabindex="0" role="group" aria-label="${describe(w).name}">${box(w)}<span class="lbl" aria-hidden="true">${describe(w).name}</span></div>`

const drawn = new WeakMap<Element, string>()
/** Brings every widget on the page up to date, touching only those that changed. */
export function refresh() {
  $$('[data-widget]').forEach(el => {
    const w: Widget = JSON.parse(el.dataset.widget!),
      [inside, look] = draw(w),
      now = String(inside)
    el.className = `wbox k-${w.kind} s-${w.style || 'first'} ${w.size} ${look && 'l-' + look} ${w.color && 'c-' + w.color}`
    if (drawn.get(el) === now) return
    const turn = turning(el)
    put(el, raw(now))
    turn()
    drawn.set(el, now)
    $$('.sec', el).forEach(sec => (sec.style.animationDelay = -(Date.now() % 60000) + 'ms'))
  })
}
setInterval(refresh, 5000)
everyMinute(refresh)
// A running timer changes every second.
setInterval(() => {
  const running = $$('.k-timer').some(el => el.dataset.widget!.includes('"ends"'))
  if (running) refresh()
  mine().forEach(s => {
    const w = s.widget
    if (w?.kind !== 'timer' || !w.ends || w.ends > Date.now()) return
    const late = Date.now() - w.ends
    delete w.ends
    keep(w)
    if (late < 60000) {
      ring()
      toast(`${w.text || 'Timer'} is done`)
    }
  })
}, 1000)
const mine = () => state.me?.layout ?? []

let sound: AudioContext | undefined
/** Three soft notes. Browsers only allow it after a tap, which starting the timer was. */
function ring() {
  if (!sound) return
  for (const [i, f] of [660, 880, 1100].entries()) {
    const o = sound.createOscillator(),
      g = sound.createGain(),
      at = sound.currentTime + i * 0.22
    o.frequency.value = f
    g.gain.setValueAtTime(0.0001, at)
    g.gain.exponentialRampToValueAtTime(0.18, at + 0.02)
    g.gain.exponentialRampToValueAtTime(0.0001, at + 0.6)
    o.connect(g).connect(sound.destination)
    o.start(at)
    o.stop(at + 0.65)
  }
}

/** Where a widget is on the launcher. */
export const boxOf = (w: Widget) =>
  $$('#home [data-widget]')[
    mine()
      .flatMap(s => s.widget ?? [])
      .indexOf(w)
  ]
/** Saves what changed in a widget, and shows it. */
export function keep(w: Widget) {
  redraw(w)
  flush(true)
}
function redraw(w: Widget) {
  const el = boxOf(w)
  if (el) el.dataset.widget = JSON.stringify(w)
  refresh()
}
let due: number | undefined
/** The same, for something that changes with every key or slide: it's saved once that stops for a moment. */
export function keepSoon(w: Widget) {
  redraw(w)
  clearTimeout(due)
  due = window.setTimeout(flush, 500, true)
}
/** Saves now what was still waiting to be. */
export function flush(always = false) {
  if (!always && due === undefined) return
  clearTimeout(due)
  due = undefined
  saveSlots(mine())
}
addEventListener('pagehide', () => flush())
document.addEventListener('visibilitychange', () => document.hidden && flush())
/** Gives a widget other settings. It stays the same object, which is how the launcher finds it. */
function become(w: Widget, to: Widget) {
  for (const k of Object.keys(w)) delete w[k as keyof Widget]
  Object.assign(w, to)
}
/** Starts or pauses a timer. Always from a tap, or the browser wouldn't let it make a sound later. */
export function toggleTimer(w: Widget) {
  sound ??= new AudioContext()
  if (w.ends) {
    w.left = leftOf(w)
    delete w.ends
  } else {
    w.ends = Date.now() + leftOf(w)
    delete w.left
  }
  keep(w)
}
/** A tap on a part of a widget that does something by itself. False when it wasn't on one. */
export function tapWidget(w: Widget, target: Element) {
  if (w.kind === 'tracker' && target.closest('[data-add]')) setCount(w, today(), countOn(w) + 1)
  else if (w.kind === 'timer' && target.closest('[data-go]')) toggleTimer(w)
  else if (w.kind === 'note' && w.style === 'list') {
    const at = target.closest<HTMLElement>('[data-line]')?.dataset.line
    if (at === undefined) return false
    w.text = lines(w)
      .map((l, i) => (l.done !== (i === Number(at)) ? '[x] ' : '') + l.text)
      .join('\n')
    keep(w)
  } else return false
  return true
}
export const countOn = (w: Widget, day = today()) => w.log?.[day] ?? 0
/** How many days a tracker remembers. */
export const history = 150
export function setCount(w: Widget, day: string, n: number) {
  const log = { ...w.log, [day]: Math.min(10000, Math.max(0, Math.round(n) || 0)) }
  w.log = Object.fromEntries(
    Object.entries(log)
      .filter(x => x[1])
      .sort()
      .slice(-history),
  )
  keep(w)
}
/** What a widget adds to its own menu. */
export function widgetChoices(w: Widget): Choice[] {
  if (w.kind === 'tracker' && w.log?.[today()]) return [{ icon: 'minus', text: 'Remove one', run: () => setCount(w, today(), countOn(w) - 1) }]
  if (w.kind === 'timer' && (w.ends || w.left))
    return [
      {
        icon: 'reset',
        text: 'Reset timer',
        run: () => {
          delete w.ends
          delete w.left
          keep(w)
        },
      },
    ]
  return []
}
onData(refresh)

export function removeWidget(list: Slot[], s: Slot, done: () => unknown) {
  clearTimeout(due) // the whole list is saved here
  due = undefined
  const at = list.indexOf(s)
  saveSlots(list.filter(x => x !== s))
  done()
  toast('Widget removed', () => {
    const now = [...mine()]
    now.splice(Math.min(at, now.length), 0, s)
    saveSlots(now)
    if (maybe('#home')) done()
  })
}

/** Only what its kind uses, so nothing set while looking at another one is kept. */
function tidy(w: Widget): Widget {
  const { kind, size, color, style } = w,
    keep: Partial<Widget> = {
      clock: style === 'world' ? { zones: w.zones ?? worldly, names: w.names } : { zone: w.zone || undefined, place: (w.zone && w.place) || undefined },
      weather: { place: w.place, lat: w.lat, lon: w.lon, here: w.here || undefined },
      calendar: {},
      status: {},
      countdown: { text: w.text?.trim() || undefined, date: w.date, from: w.from },
      progress: { span: w.span },
      note: { text: w.text?.trim() },
      tracker: { text: w.text?.trim() || undefined, unit: w.unit?.trim() || undefined, goal: w.goal || 8, log: w.log },
      timer: { text: w.text?.trim() || undefined, minutes: w.minutes || 5, ends: w.ends, left: w.left },
      moon: w.place ? { place: w.place, lat: w.lat, lon: w.lon, here: w.here || undefined } : {},
      app: { app: w.app, stat: w.stat || undefined },
    }[kind]
  return { kind, size, ...(color && { color }), ...(style && { style }), ...keep }
}

/** Every look a kind has, the small ones first. */
const looks = (w: Widget) =>
  (['small', 'medium'] as const).map(size => ({
    size,
    list: w.kind === 'app' ? appChoices(statsOf(w.app!).got ?? [], size) : styles[w.kind].map(([style, name]) => ({ style, name, stat: undefined })),
  }))

/** Whether it has what it can't do without. */
const ready = (w: Widget) => (w.kind === 'weather' ? !!w.place : w.kind === 'countdown' ? !!w.date : true)

/** The gallery: what to add on the left, how it can look on the right. For a widget that's there already, only the right side,
 * and what's changed is kept right away. */
export function editWidget(list: Slot[], s: Slot | null, done: () => unknown) {
  const live = s?.widget,
    was = live && { ...live },
    w: Widget = live ? { ...live } : { kind: 'clock', size: 'small' },
    apps = state.apps.filter(a => a.data)
  const d = dialog(
    s ? `Edit ${describe(w).name.toLowerCase() === 'app' ? 'widget' : describe(w).name}` : 'Add widget',
    html`<form class="gallery ${s && 'one'}">${
      !s &&
      html`<div class="gkinds" role="group" aria-label="Widgets">${kinds.filter(([k]) => k !== 'status' || state.me?.can.apps).map(([k, i, t]) => html`<button type="button" class="nav" data-kind="${k}">${ic(i)}<span>${t}</span></button>`)}
      ${(apps.length > 0 || state.me?.can.apps) && html`<h3>Your apps</h3>`}${apps.map(a => html`<button type="button" class="nav" data-kind="app" data-of="${a.id}">${face(a, true)}<span>${a.name}</span></button>`)}${state.me?.can.apps && html`<button type="button" class="nav" id="connect">${ic('plus')}<span>Connect an app</span></button>`}</div>`
    }
    <div class="stage" role="group" aria-label="Style"></div>
    <div class="gside">${err}<div id="wopts"></div><div class="f"><span>Color</span><div class="swatches" role="group" aria-label="Color">${swatches.map(([c, t]) => html`<button type="button" class="sw ${c === 'auto' ? 'match' : c && 'c-' + c}" data-swatch="${c}" aria-label="${t}" title="${t}"></button>`)}</div></div></div>
    ${foot(html`${s && html`<button type="button" class="btn left" id="wdel">Remove</button><button type="button" class="btn" id="undo">Cancel</button>`}<button class="btn pri">${s ? 'Done' : 'Add widget'}</button>`)}</form>`,
  )
  d.classList.add('wide')
  if (s) d.classList.add('one')
  d.addEventListener('close', () => d.classList.remove('wide', 'one'), { once: true })

  const stage = $('.stage', d)
  const set = (to: Widget) => {
    if (!live || JSON.stringify(to) === JSON.stringify(live)) return
    const other = to.size !== live.size
    become(live, to)
    if (other) done()
    keepSoon(live)
  }
  const preview = () => {
    if (live && ready(w)) {
      // It may have been started, or have finished, meanwhile.
      if (w.kind === 'timer' && w.minutes === live.minutes) Object.assign(w, { ends: live.ends, left: live.left })
      set(tidy(w))
    }
    $('.err', d).hidden = true
    const at = stage.scrollTop
    put(
      stage,
      looks(w).map(
        ({ size, list }) =>
          html`<h3>${size === 'small' ? 'Small' : 'Medium'}</h3>${list.map(({ stat, style, name }) => html`<button type="button" data-size="${size}" data-style="${style}" data-stat="${stat}">${box({ ...tidy({ ...w, size, style, stat }), sample: true })}<span>${name}</span></button>`)}`,
      ),
    )
    stage.scrollTop = at
    $$('[data-style]', stage).forEach(
      b =>
        (b.onclick = () => {
          const style = b.dataset.style!,
            other = style !== (w.style ?? '')
          w.size = b.dataset.size as Widget['size']
          w.style = style
          w.stat = b.dataset.stat || undefined
          if (other) options($('#wopts', d), w, preview, !!s)
          if (s) preview()
          else press()
        }),
    )
    refresh()
    press()
  }
  const press = () => {
    const is = (q: string, on: (b: HTMLElement) => boolean) => $$(q, d).forEach(b => b.setAttribute('aria-pressed', String(on(b))))
    is('[data-kind]', b => b.dataset.kind === w.kind && (w.kind !== 'app' || Number(b.dataset.of) === w.app))
    is('[data-style]', b => b.dataset.size === w.size && b.dataset.style === (w.style ?? '') && (b.dataset.stat ?? '') === (w.stat ?? ''))
    // The first one is whatever color this widget has by itself.
    const probe = document.createElement('div')
    probe.hidden = true
    probe.className = `wbox k-${w.kind} s-${w.style || 'first'} l-${draw({ ...w, color: '' })[1]}`
    stage.append(probe)
    $("[data-swatch='']", d).style.setProperty('--bg', getComputedStyle(probe).getPropertyValue('--bg'))
    probe.remove()
    is('[data-swatch]', b => b.dataset.swatch === (w.color ?? ''))
  }
  const choose = () => {
    options($('#wopts', d), w, preview, !!s)
    preview()
  }
  // Only the styles scroll. scrollIntoView would move whatever they're in as well.
  const find = () => {
    const b = maybe("[data-style][aria-pressed='true']", stage)
    if (!b) return
    const r = b.getBoundingClientRect(),
      s = stage.getBoundingClientRect()
    if (r.bottom > s.bottom || r.top < s.top) stage.scrollTop += r.top - s.top - (s.height - r.height) / 2
  }
  // An app's values are only known once it has answered.
  let had = w.kind === 'app' ? statsOf(w.app!).got : undefined
  const off = onData(() => {
    const got = w.kind === 'app' ? statsOf(w.app!).got : undefined
    if (got === had) return
    const first = !had
    had = got
    preview()
    if (first) find()
  })
  d.addEventListener('close', off, { once: true })
  choose()
  find()
  const connect = maybe('#connect', d)
  if (connect)
    connect.onclick = () => {
      d.close()
      void show('/admin/apps')
    }
  $$('[data-kind]', d).forEach(
    b =>
      (b.onclick = () => {
        w.kind = b.dataset.kind as Kind
        w.app = Number(b.dataset.of) || undefined
        w.style = ''
        w.stat = undefined
        w.size = 'small'
        had = undefined
        stage.scrollTop = 0
        choose()
      }),
  )
  $$('[data-swatch]', d).forEach(
    b =>
      (b.onclick = () => {
        w.color = b.dataset.swatch
        preview()
      }),
  )
  const del = maybe('#wdel', d)
  if (del)
    del.onclick = () => {
      d.close()
      if (s) removeWidget(list, s, done)
    }
  if (s) {
    d.addEventListener('close', () => flush(), { once: true })
    $('#undo', d).onclick = () => {
      if (was) set(was)
      d.close()
    }
  }
  onSubmit($<HTMLFormElement>('form', d), () => {
    if (w.kind === 'weather' && !w.place) throw new Error('Choose a location.')
    if (w.kind === 'countdown' && !w.date) throw new Error('Choose a date.')
    if (s) return d.close()
    const widget = tidy(w)
    if (widget.kind === 'countdown') widget.from ??= today()
    saveSlots([{ folder: '', apps: [], widget }, ...list])
    d.close()
    done()
  })
}

/** The settings of one kind of widget. */
function options(el: HTMLElement, w: Widget, changed: () => void, editing: boolean) {
  if (w.kind === 'clock' && w.style === 'world') {
    const l = citiesOf(w)
    const keep = () => {
      w.zones = l.map(c => c.zone)
      w.names = l.map(c => (c.zone ? c.name : ''))
      options(el, w, changed, editing)
      changed()
    }
    put(
      el,
      html`<div class="f"><span>Cities</span><div class="picked">${l.map(({ zone, name }, i) => html`<div class="in"><input value="${name}" aria-label="City ${i + 1}" placeholder="Search for a city" autocomplete="off"><span class="mut num">${timeOf(there(zone))}</span><button type="button" class="iconbtn grab" aria-label="Move ${name}" title="Drag, or use the arrow keys">${ic('grip')}</button></div>`)}</div><div id="wfound" class="opts short" role="group" aria-label="Cities" hidden></div></div>`,
    )
    const box = $('.picked', el)
    $$<HTMLInputElement>('input', box).forEach((q, i) =>
      cities(q, $('#wfound', el), l.some((c, n) => !c.zone && n !== i) ? '' : 'Local time', c => {
        l[i] = c
        keep()
      }),
    )
    reorder(box, l, at => {
      keep()
      if (at !== undefined) $$('.grab', el)[at]?.focus()
    })
  } else if (w.kind === 'clock') {
    put(
      el,
      html`<div class="f"><label for="wcity">City</label><input class="in" id="wcity" value="${w.zone ? cityName(w) : 'Local time'}" placeholder="Search for a city" autocomplete="off"><div id="wfound" class="opts short" role="group" aria-label="Cities" hidden></div></div>`,
    )
    cities($('#wcity', el), $('#wfound', el), 'Local time', c => {
      w.zone = c.zone
      w.place = c.zone && c.name
      $<HTMLInputElement>('#wcity', el).value = c.name
      changed()
    })
  } else if (w.kind === 'note' && !editing) {
    // Once it's there, it's written in where it's opened.
    put(
      el,
      html`<label class="f">${w.style === 'list' ? 'Items, one per line' : 'Note'}<textarea class="in" id="wtext" rows="4" maxlength="2000">${w.text}</textarea></label>`,
    )
    typed(el, '#wtext', v => (w.text = v), changed)
  } else if (w.kind === 'countdown') {
    put(
      el,
      html`<label class="f">Name<input class="in" id="wtext" value="${w.text}" maxlength="40" placeholder="Vacation" autocomplete="off"></label><div class="f"><span>Date</span><div id="wdate" class="datepick"></div></div>`,
    )
    typed(el, '#wtext', v => (w.text = v), changed)
    datePicker($('#wdate', el), w.date, 'Date', v => {
      w.date = v
      changed()
    })
  } else if (w.kind === 'tracker') {
    put(
      el,
      html`<label class="f">Name<input class="in" id="wtext" value="${w.text}" maxlength="24" placeholder="Water" autocomplete="off"></label><div class="pair"><label class="f">Daily goal<input class="in" id="wgoal" type="number" min="1" max="1000" value="${w.goal ?? 8}"></label><label class="f">Unit<input class="in" id="wunit" value="${w.unit}" maxlength="12" placeholder="cups" autocomplete="off"></label></div>`,
    )
    typed(el, '#wtext', v => (w.text = v), changed)
    typed(el, '#wunit', v => (w.unit = v), changed)
    typed(el, '#wgoal', v => (w.goal = Math.min(1000, Math.max(1, Math.round(Number(v)) || 1))), changed)
  } else if (w.kind === 'timer') {
    put(
      el,
      html`<div class="pair"><label class="f">Name<input class="in" id="wtext" value="${w.text}" maxlength="24" placeholder="Tea" autocomplete="off"></label><label class="f">Minutes<input class="in" id="wmin" type="number" min="1" max="1440" value="${w.minutes ?? 5}"></label></div>`,
    )
    typed(el, '#wtext', v => (w.text = v), changed)
    typed(
      el,
      '#wmin',
      v => {
        w.minutes = Math.min(1440, Math.max(1, Math.round(Number(v)) || 1))
        w.ends = w.left = undefined
      },
      changed,
    )
  } else if (w.kind === 'progress') {
    const spans = [
      ['year', 'Year'],
      ['month', 'Month'],
      ['day', 'Day'],
    ] as const
    put(
      el,
      html`<div class="f"><span>Show</span><div class="seg" role="group" aria-label="Show">${spans.map(([v, t]) => html`<button type="button" data-span="${v}" aria-pressed="${v === (w.span ?? 'year')}">${t}</button>`)}</div></div>`,
    )
    $$('[data-span]', el).forEach(
      b =>
        (b.onclick = () => {
          w.span = b.dataset.span as Widget['span']
          $$('[data-span]', el).forEach(x => x.setAttribute('aria-pressed', String(x === b)))
          changed()
        }),
    )
  } else if (w.kind === 'weather' || w.kind === 'moon') {
    const weather = w.kind === 'weather'
    put(
      el,
      html`<div class="f"><label for="wplace">Location</label><input class="in" id="wplace" value="${w.place && placeOf(w)}" placeholder="${(!weather && spotOf(w)?.name) || 'Search for a city'}" autocomplete="off"><button type="button" class="btn" id="whereami">${ic('pin')}Use current location</button>
      <div id="wfound" class="opts short" role="group" aria-label="Locations" hidden></div><small class="mut">${weather ? html`Forecast by <a class="link" href="https://open-meteo.com" target="_blank" rel="noopener">Open-Meteo</a>` : 'Used for sky events'}</small></div>`,
    )
    places(el, w, changed)
  } else put(el, html``)
}
function typed(el: HTMLElement, q: string, set: (v: string) => unknown, changed: () => void) {
  const i = $<HTMLInputElement>(q, el)
  i.oninput = () => {
    set(i.value)
    changed()
  }
}

interface City {
  name: string
  zone: string
}
const regions = new Intl.DisplayNames([], { type: 'region' })
/** DE as "Germany", and US-WA as "WA, United States". */
const regionOf = (code: string) => {
  const [land = '', state] = code.split('-')
  return [state, land && regions.of(land)].filter(Boolean).join(', ')
}
const known = (zone: string) => {
  try {
    return !!new Intl.DateTimeFormat([], { timeZone: zone })
  } catch {
    return false // newer than this browser
  }
}
/** Searches for a city and its time zone. This server has the list, so nothing is sent anywhere else. */
function cities(q: HTMLInputElement, list: HTMLElement, local: string, pick: (c: City) => unknown) {
  let was = q.value
  let timer: number | undefined
  const show = (found: (City & { in: string })[], none = '') => {
    put(
      list,
      found.length
        ? found.map(
            (c, i) =>
              html`<button type="button" class="opt" data-city="${i}"><span class="two"><b>${c.name}</b><small class="mut">${c.in && regionOf(c.in)}</small></span><span class="mut num">${timeOf(there(c.zone))}</span></button>`,
          )
        : html`<p class="none mut">${none}</p>`,
    )
    list.hidden = false
    $$('[data-city]', list).forEach(
      b =>
        (b.onclick = () => {
          list.hidden = true
          was = found[Number(b.dataset.city)]!.name
          pick(found[Number(b.dataset.city)]!)
        }),
    )
  }
  const mine = local ? [{ name: local, zone: '', in: '' }] : []
  const start = () => (mine.length ? show(mine) : (list.hidden = true))
  q.onfocus = () => {
    q.select()
    start()
  }
  // Leaving without choosing one keeps what was there. Not when it's to press one of those found.
  q.onblur = e => {
    if (list.contains(e.relatedTarget as Node)) return
    clearTimeout(timer)
    q.value = was
    list.hidden = true
  }
  list.onmousedown = e => e.preventDefault()
  q.onkeydown = e => {
    if (e.key !== 'Enter') return
    e.preventDefault() // it would finish the whole form
    if (!list.hidden) maybe('[data-city]', list)?.click()
  }
  q.oninput = () => {
    clearTimeout(timer)
    const asked = q.value.trim()
    if (!asked) return start()
    timer = window.setTimeout(async () => {
      let found: (City & { in: string })[] = [],
        failed = ''
      try {
        found = (await api<(City & { in: string })[]>('GET', '/api/cities?q=' + encodeURIComponent(asked))).filter(c => known(c.zone))
      } catch (e) {
        failed = said(e)
      }
      if (q.value.trim() === asked) show([...mine.filter(c => c.name.toLowerCase().startsWith(asked.toLowerCase())), ...found], failed || 'No results')
    }, 120)
  }
}

function places(el: HTMLElement, w: Widget, changed: () => void) {
  const q = $<HTMLInputElement>('#wplace', el),
    list = $('#wfound', el),
    wrong = $('.err', q.form!)
  const set = (p: { place: string; lat: number; lon: number }, here: boolean) => {
    Object.assign(w, { place: p.place, lat: p.lat, lon: p.lon, here })
    q.value = p.place
    list.hidden = wrong.hidden = true
    changed()
  }
  const me = $<HTMLButtonElement>('#whereami', el)
  me.onclick = () =>
    attempt(
      me,
      async () => {
        const at = await locate(),
          { near } = await api<Forecast>('GET', `/api/weather?lat=${at.lat}&lon=${at.lon}`)
        set({ place: near || 'Current location', ...at }, true)
      },
      wrong,
    )
  let timer: number | undefined
  q.onfocus = () => q.select()
  q.oninput = () => {
    clearTimeout(timer)
    w.place = '' // until one is chosen
    const asked = q.value.trim()
    list.hidden = true
    if (asked.length < 2) return
    timer = window.setTimeout(async () => {
      let found: Place[] = [],
        failed = ''
      try {
        found = await api<Place[]>('GET', '/api/places?q=' + encodeURIComponent(asked))
      } catch (e) {
        failed = said(e)
      }
      if (q.value.trim() !== asked || w.place) return
      put(
        list,
        found.length
          ? found.map(
              (p, i) =>
                html`<button type="button" class="opt" data-place="${i}"><span class="two"><b>${p.place}</b><small class="mut">${p.in}</small></span></button>`,
            )
          : html`<p class="none mut">${failed || 'No results'}</p>`,
      )
      list.hidden = false
      $$('[data-place]', list).forEach(b => (b.onclick = () => set(found[Number(b.dataset.place)]!, false)))
    }, 300)
  }
}
