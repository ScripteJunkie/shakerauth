import { amount, brief, count, fewer, shareOf, statsOf, written } from './appwidget'
import { dayKey, deg, everyMinute, firstDay, hourName, live, midnight, narrow, onData, pct, rainfall, ring, speed, timeOf, times } from './bits'
import { cityOf, worldly } from './clocks'
import { plural } from './data'
import { sights } from './astro'
import { countShare, dateOf, dayOf, daysOf, dissolve, today } from './days'
import { clockOf, leftOf, lines } from './doing'
import { face } from './icons'
import {
  clockAt,
  daylight,
  forecastFor,
  globe,
  inDays,
  litAt,
  minutes,
  moonAt,
  orrery,
  phase,
  phaseName,
  placeOf,
  quarterNames,
  quarters,
  scene,
  sky,
  isSouth,
  skyEvents,
  spotOf,
} from './skies'
import { state } from './state'
import type { Metric, Widget } from './types'
import { $, $$, Html, html, ic, maybe, put, raw, refocus, toast, twice } from './ui'
import { boxOf, countOn, describe, flush, history, keep, keepSoon, setCount, toggleTimer } from './widgets'

// What a widget opens into: the same thing with room to read more and to change what's in it. How it looks is set in its editor.

/** Draws into the panel. What it returns draws again, when there's new data and each minute. */
type View = (el: HTMLElement, w: Widget) => void | (() => void)

const d = document.createElement('dialog')
d.id = 'expand'
document.body.append(d)

const calm = () => matchMedia('(prefers-reduced-motion: reduce)').matches
let box: HTMLElement | undefined, again: (() => void) | undefined, tick: number | undefined

export const opensWidget = (w: Widget) =>
  w.kind === 'app' ? !!state.apps.find(a => a.id === w.app)?.data : w.kind === 'clock' ? w.style === 'world' || !!w.zone : w.kind in views

const named = (w: Widget) =>
  w.kind === 'weather'
    ? placeOf(w)
    : w.kind === 'note'
      ? w.style === 'list'
        ? 'Checklist'
        : 'Note'
      : w.kind === 'clock'
        ? 'World clock'
        : w.kind === 'moon'
          ? 'Astronomy'
          : w.text || describe(w).name

/** The panel has the colors its widget has at the time. */
function paint() {
  if (!box?.isConnected) return
  const css = getComputedStyle(box)
  for (const v of ['--bg', '--fg', '--hot', '--soft', '--off']) d.style.setProperty(v, css.getPropertyValue(v))
  // What's written on the text's own color or on the accent. A gradient can't be a text color.
  const bg = css.getPropertyValue('--bg'),
    glass = box.classList.contains('c-glass'),
    light = /^\s*#f|^\s*rgb\(2[0-9]{2}|^\s*oklch\(0\.[6-9]/i.test(css.getPropertyValue('--fg'))
  d.style.colorScheme = light ? 'dark' : 'light'
  d.style.setProperty('--on', glass ? 'var(--panel)' : bg.includes('gradient') ? (light ? '#101013' : '#fff') : bg)
  // The one color to go on with below it, behind a phone's toolbar: a gradient's last, which is where it ends.
  document.documentElement.style.setProperty(
    '--end',
    glass ? 'var(--panel)' : bg.includes('gradient') ? (bg.match(/#[0-9a-f]{3,8}|(?:rgb|hsl|oklch|color)\([^()]*\)/gi)?.at(-1) ?? '#000') : bg,
  )
  d.classList.toggle('see', box.classList.contains('c-glass'))
}

export function openWidget(w: Widget, edit: () => void, launch?: () => void) {
  if (!opensWidget(w) || d.open) return
  box = boxOf(w)
  const a = w.kind === 'app' && state.apps.find(a => a.id === w.app)
  paint()
  d.className = `${d.classList.contains('see') ? 'see' : ''} x-${w.kind} s-${w.style || 'first'}`
  put(
    d,
    html`<div class="xbg"></div><div class="xh">${a && face(a, true)}<h2 id="xt" class="cut" tabindex="-1" autofocus>${named(w)}</h2>${launch && html`<button class="xb" id="xopen">${ic('open')}Open</button>`}<button class="xi" id="xedit" aria-label="Edit widget" title="Edit widget">${ic('pencil')}</button><button class="xi" id="xclose" aria-label="Close" title="Close">${ic('x')}</button></div><div class="xm"></div>`,
  )
  d.setAttribute('aria-labelledby', 'xt')
  $('#xclose', d).onclick = () => void shut()
  $('#xedit', d).onclick = () => void shut().then(edit)
  const go = maybe('#xopen', d)
  if (go && launch) go.onclick = () => void shut().then(launch)
  again = views[w.kind]!($('.xm', d), w) ?? undefined
  d.showModal()
  const first = maybe('[data-first]', d)
  // On a phone the keyboard would cover half of it before anyone asked to write.
  if (first && matchMedia('(pointer: fine)').matches) first.focus()
  void move(true)
}

/** Grows the panel out of the widget, or back into it. */
async function move(opening: boolean) {
  if (!box?.isConnected || calm()) return
  const from = box.getBoundingClientRect(),
    to = d.getBoundingClientRect(),
    spring = 'linear(0, 0.009, 0.035 2.1%, 0.141 4.4%, 0.723 12.9%, 0.938 16.7%, 1.017 20.5%, 1.049 24.5%, 1.045 30%, 1.012 42%, 0.999 55%, 1)',
    time: KeyframeAnimationOptions = opening
      ? { duration: 560, easing: spring, fill: 'backwards' }
      : { duration: 230, easing: 'cubic-bezier(.4,0,.2,1)', fill: 'forwards', direction: 'reverse' }
  box.style.opacity = '0'
  const all = [
    $('.xbg', d).animate(
      [
        {
          inset: `${from.top - to.top}px ${to.right - from.right}px ${to.bottom - from.bottom}px ${from.left - to.left}px`,
          borderRadius: getComputedStyle(box).borderRadius,
        },
        { inset: '0px', borderRadius: '30px' },
      ],
      time,
    ),
    ...['.xh', '.xm'].map(q =>
      $(q, d).animate(
        [{ opacity: 0 }, { opacity: 1 }],
        opening ? { duration: 200, delay: 120, fill: 'backwards' } : { duration: 90, fill: 'forwards', direction: 'reverse' },
      ),
    ),
  ]
  await Promise.allSettled(all.map(a => a.finished))
}

let closing = false
async function shut() {
  if (closing || !d.open) return
  closing = true
  const at = document.activeElement
  if (at instanceof HTMLElement && d.contains(at)) at.blur() // which keeps what was still being typed
  flush()
  d.classList.add('closing')
  await move(false)
  d.close()
}
d.addEventListener('cancel', e => {
  e.preventDefault()
  void shut()
})
d.addEventListener('click', e => e.target === d && void shut())
d.addEventListener('close', () => {
  closing = false
  again = undefined
  clearInterval(tick)
  flush()
  if (box) box.style.opacity = ''
  box = undefined
  d.className = ''
  put(d, '')
})
const redo = () => {
  if (!d.open || closing) return
  again?.()
  paint()
}
onData(redo)
everyMinute(redo)

/** Draws again without losing what has the focus. */
function draw(el: HTMLElement, h: Html) {
  const id = document.activeElement?.id,
    top = el.scrollTop,
    side = maybe('.hours', el)?.scrollLeft
  put(el, h)
  el.scrollTop = top
  if (side) $('.hours', el).scrollLeft = side
  if (id && !el.contains(document.activeElement)) refocus(maybe('#' + CSS.escape(id), el))
}
const fact = (name: string, value: Html | string, more: Html | string = '') =>
  html`<div class="fact"><span class="m">${name}</span><b>${value}</b>${more && html`<span class="m">${more}</span>`}</div>`

// Notes

const limit = 2000
const note: View = (el, w) => {
  if (w.style === 'list') return checklist(el, w)
  put(
    el,
    html`<textarea id="xtext" data-first maxlength="${limit}" placeholder="Write a note" aria-label="Note">${raw('\n')}${w.text}</textarea><p class="m left" hidden></p>`,
  )
  const t = $<HTMLTextAreaElement>('#xtext', el)
  const room = () => {
    const n = limit - t.value.length,
      p = $('.left', el)
    p.hidden = n > 200
    p.textContent = plural(n, 'character') + ' left'
  }
  t.oninput = () => {
    w.text = t.value
    keepSoon(w)
    room()
  }
  t.setSelectionRange(t.value.length, t.value.length)
  room()
}

function checklist(el: HTMLElement, w: Widget) {
  const list = lines(w)
  put(
    el,
    html`<div class="items"></div><form class="new"><span class="plus">${ic('plus')}</span><input id="xnew" data-first placeholder="Add item" aria-label="Add item" autocomplete="off" maxlength="200"></form>
    <div class="acts"><button class="xb" id="xdone">Clear completed</button></div>`,
  )
  const items = $('.items', el),
    add = $<HTMLInputElement>('#xnew', el),
    done = $<HTMLButtonElement>('#xdone', el)
  const save = () => {
    w.text = list
      .filter(l => l.text.trim())
      .map(l => (l.done ? '[x] ' : '') + l.text)
      .join('\n')
    keepSoon(w)
    done.hidden = !list.some(l => l.done)
  }
  const fits = (more: string) => {
    if ((w.text ?? '').length + more.length + 5 <= limit) return true
    toast('This list is full.')
    return false
  }
  const show = (at?: number) => {
    put(
      items,
      list.map(
        (l, i) =>
          html`<div class="item ${l.done && 'done'}" data-i="${i}"><button class="tick" role="checkbox" aria-checked="${l.done}" aria-label="${l.text}">${l.done && ic('check')}</button><input value="${l.text}" maxlength="200" aria-label="Item ${i + 1}" autocomplete="off"><button class="xi rm" aria-label="Remove ${l.text}" title="Remove">${ic('x')}</button><button class="xi grab" aria-label="Move ${l.text}" title="Drag, or use the arrow keys">${ic('grip')}</button></div>`,
      ),
    )
    done.hidden = !list.some(l => l.done)
    $$('.item', items).forEach((row, i) => {
      const field = $<HTMLInputElement>('input', row),
        grab = $('.grab', row)
      $('.tick', row).onclick = () => {
        list[i]!.done = !list[i]!.done
        save()
        show()
        $$('.tick', items)[i]?.focus()
      }
      $('.rm', row).onclick = () => {
        list.splice(i, 1)
        save()
        show()
        ;($$('.rm', items)[Math.min(i, list.length - 1)] ?? add).focus()
      }
      field.oninput = () => {
        if (!fits(field.value.slice(list[i]!.text.length))) return void (field.value = list[i]!.text)
        list[i]!.text = field.value
        save()
      }
      field.onblur = () => {
        // One that was emptied goes, once something else isn't about to be clicked.
        if (!field.value.trim() && !closing) setTimeout(() => list[i]?.text.trim() === '' && field.isConnected && (list.splice(i, 1), show()), 150)
      }
      field.onkeydown = e => {
        if (e.key === 'Enter' && field.value.trim()) {
          e.preventDefault()
          list.splice(i + 1, 0, { done: false, text: '' })
          show(i + 1)
        } else if (e.key === 'Backspace' && !field.value) {
          e.preventDefault()
          list.splice(i, 1)
          save()
          show(Math.max(0, i - 1))
        }
      }
      grab.onkeydown = e => {
        const to = i + ({ ArrowUp: -1, ArrowDown: 1 }[e.key] ?? 0)
        if (to === i || to < 0 || to >= list.length) return
        e.preventDefault()
        list.splice(to, 0, ...list.splice(i, 1))
        save()
        show()
        $$('.grab', items)[to]?.focus()
      }
      grab.onpointerdown = e => {
        grab.setPointerCapture(e.pointerId)
        row.classList.add('moving')
        grab.onpointermove = m => {
          const over = $$('.item', items).find(r => {
            const b = r.getBoundingClientRect()
            return r !== row && m.clientY > b.top + b.height * 0.3 && m.clientY < b.bottom - b.height * 0.3
          })
          if (!over) return
          const down = row.compareDocumentPosition(over) & Node.DOCUMENT_POSITION_FOLLOWING
          over[down ? 'after' : 'before'](row)
          grab.setPointerCapture(m.pointerId) // moving it on the page lets go
        }
        grab.onpointerup = grab.onpointercancel = () => {
          const order = $$('.item', items).map(r => list[Number(r.dataset.i)]!)
          list.splice(0, list.length, ...order)
          save()
          show()
        }
      }
    })
    if (at !== undefined) ($$<HTMLInputElement>('.item input', items)[at] ?? add).focus()
  }
  const put1 = (texts: string[]) => {
    const good = texts.map(t => t.trim().slice(0, 200)).filter(Boolean)
    if (!good.length || !fits(good.join('\n'))) return false
    list.push(...good.map(text => ({ done: false, text })))
    save()
    show()
    add.scrollIntoView({ block: 'nearest' })
    return true
  }
  $<HTMLFormElement>('.new', el).onsubmit = e => {
    e.preventDefault()
    if (put1([add.value])) add.value = ''
  }
  add.onblur = () => put1([add.value]) && (add.value = '')
  add.onpaste = e => {
    const text = e.clipboardData?.getData('text') ?? ''
    if (!text.trim().includes('\n')) return
    e.preventDefault()
    put1(text.split('\n').map(l => l.replace(/^\s*[-*•]\s+/, '')))
  }
  done.onclick = () => {
    list.splice(0, list.length, ...list.filter(l => !l.done))
    save()
    show()
    add.focus()
  }
  show()
}

// Tracker

const tracker: View = (el, w) => {
  let day = today(),
    span: 'week' | 'month' = 'week',
    back = 0
  const redraw = () => {
    const now = midnight(),
      goal = w.goal || 8,
      picked = dateOf(day),
      first = span === 'week' ? midnight(now, -((now.getDay() - firstDay() + 7) % 7) - back * 7) : new Date(now.getFullYear(), now.getMonth() - back, 1),
      n = span === 'week' ? 7 : new Date(first.getFullYear(), first.getMonth() + 1, 0).getDate(),
      days = times(n, i => midnight(first, i)),
      top = Math.max(goal, ...days.map(x => countOn(w, dayKey(x)))),
      met = (i: number) => countOn(w, dayKey(midnight(now, -i))) >= goal,
      logged = Object.keys(w.log ?? {}).filter(x => w.log![x]),
      oldest = logged.length ? Math.round((now.getTime() - dateOf(logged.sort()[0]!).getTime()) / 86400000) + 1 : 0,
      over = Math.min(30, Math.max(1, oldest)),
      mean = times(over, i => countOn(w, dayKey(midnight(now, -i)))).reduce((a, b) => a + b, 0) / over,
      best = logged.reduce((a, b) => (countOn(w, b) > countOn(w, a) ? b : a), logged[0] ?? '')
    let run = met(0) ? 1 : 0
    for (let i = 1; i < history && met(i); i++) run++
    const label = (x: Date, o: Intl.DateTimeFormatOptions) => x.toLocaleDateString([], o),
      title =
        span === 'month'
          ? label(first, { month: 'long', year: 'numeric' })
          : `${label(first, { month: 'short', day: 'numeric' })} – ${label(days[6]!, { month: 'short', day: 'numeric' })}`,
      unit = w.unit ? ' ' + w.unit : ''
    draw(
      el,
      html`<div class="count"><button class="round" id="xless" aria-label="Remove one" ${!countOn(w, day) && raw('disabled')}>${ic('less')}</button><label><input id="xcount" type="number" inputmode="numeric" min="0" max="10000" value="${countOn(w, day)}" aria-label="Count"><span class="m">of ${goal}${unit}, ${day === today() ? 'today' : label(picked, { weekday: 'long', month: 'short', day: 'numeric' })}</span></label><button class="round" id="xmore" aria-label="Add one">${ic('plus')}</button></div>
      <div class="xbar"><div class="xseg" role="group" aria-label="Period"><button id="xweek" aria-pressed="${span === 'week'}">Week</button><button id="xmonth" aria-pressed="${span === 'month'}">Month</button></div><b>${title}</b><button class="xi" id="xprev" aria-label="Earlier" ${raw(now.getTime() - first.getTime() > (history - 1) * 86400000 ? 'disabled' : '')}>${ic('left')}</button><button class="xi" id="xnext" aria-label="Later" ${raw(back ? '' : 'disabled')}>${ic('right')}</button></div>
      <div class="chart ${span}" role="group" aria-label="${title}"><i class="goal" style="bottom:${(goal / top) * 100}%"><span>${goal}</span></i>${days.map(
        x => {
          const k = dayKey(x),
            v = countOn(w, k),
            text = `${label(x, { weekday: 'short', month: 'short', day: 'numeric' })}: ${v}`
          return html`<button data-day="${k}" id="day-${k}" class="${v >= goal && 'met'} ${k === today() && 'now'}" aria-pressed="${k === day}" aria-label="${text}" ${(x > now || now.getTime() - x.getTime() > history * 86400000) && raw('disabled')}><span class="tip">${text}</span><span class="col"><i style="height:${(v / top) * 100}%"></i></span><small>${span === 'week' ? narrow(x.getDay()) : x.getDate() % 5 === 1 && x.getDate() < 31 ? x.getDate() : ''}</small></button>`
        },
      )}</div>
      <div class="facts three">${fact('Streak', plural(run, 'day'))}${fact('Daily average', count(Math.round(mean * 10) / 10), `Last ${plural(over, 'day')}`)}${fact('Best day', best ? count(countOn(w, best)) : 'None', best && label(dateOf(best), { month: 'short', day: 'numeric' }))}</div>
      <div class="acts"><button class="xb" id="xtoday" ${!countOn(w) && raw('disabled')}>Clear today</button><button class="xb" id="xall" ${!logged.length && raw('disabled')}>Clear history</button></div>`,
    )
    const field = $<HTMLInputElement>('#xcount', el),
      set = (to: number) => {
        setCount(w, day, to)
        redraw()
      }
    field.onfocus = () => field.select()
    field.onchange = () => set(Number(field.value))
    $('#xless', el).onclick = () => set(countOn(w, day) - 1)
    $('#xmore', el).onclick = () => set(countOn(w, day) + 1)
    $$('[data-day]', el).forEach(
      b =>
        (b.onclick = () => {
          day = b.dataset.day!
          redraw()
        }),
    )
    const turn = (fn: () => void) => () => {
      fn()
      redraw()
    }
    $('#xweek', el).onclick = turn(() => ([span, back] = ['week', 0]))
    $('#xmonth', el).onclick = turn(() => ([span, back] = ['month', 0]))
    $('#xprev', el).onclick = turn(() => back++)
    $('#xnext', el).onclick = turn(() => back--)
    twice($('#xtoday', el), 'Clear today?', () => {
      setCount(w, today(), 0)
      redraw()
    })
    twice($('#xall', el), 'Clear all days?', () => {
      w.log = {}
      keep(w)
      redraw()
    })
  }
  redraw()
}

// Weather

const uvName = (n: number) => (n < 3 ? 'Low' : n < 6 ? 'Moderate' : n < 8 ? 'High' : n < 11 ? 'Very high' : 'Extreme')
const weather: View = (el, w) => {
  const redraw = () => {
    const { got: f, failed } = forecastFor(w)
    if (!f?.hours?.length || !f.days.length) return draw(el, html`<p class="m wait">${failed ? "Couldn't load weather" : f ? 'No forecast' : 'Loading'}</p>`)
    const day = f.days[0]!,
      t = f.hours.map(h => h.temp),
      low = Math.min(...t),
      range = Math.max(1, Math.max(...t) - low),
      n = f.hours.length,
      wide = 56,
      y = (v: number) => 44 - ((v - low) / range) * 34,
      least = Math.min(...f.days.map(x => x.low)),
      most = Math.max(least + 1, ...f.days.map(x => x.high)),
      [wind, unit] = speed(f.wind),
      up = f.sunrise ? minutes(f.sunrise) : 0,
      down = f.sunset ? minutes(f.sunset) : 0,
      there = new Date(Date.now() + f.offset * 1000),
      m = there.getUTCHours() * 60 + there.getUTCMinutes(),
      p = (x: number) => ((x / 1440) * 100).toFixed(1) + '%'
    draw(
      el,
      html`<div class="current"><b class="num">${deg(f.now)}</b><span><b>${ic(sky(f.code, f.day)[0])}${sky(f.code, f.day)[1]}</b><span class="m">Feels like ${deg(f.feels)}</span><span class="m">High ${deg(day.high)}, low ${deg(day.low)}</span></span></div>
      <h3>Next 24 hours</h3><div class="hours" tabindex="0" role="group" aria-label="Next 24 hours"><div class="strip" style="width:${n * wide}px"><div class="hrow">${f.hours.map((h, i) => html`<span class="m">${i ? hourName(h.hour) : 'Now'}</span>`)}</div><div class="hrow">${f.hours.map(h => html`<span title="${sky(h.code, h.day)[1]}">${ic(sky(h.code, h.day)[0])}</span>`)}</div>
      <div class="hrow temps">${f.hours.map(h => html`<b style="top:${y(h.temp).toFixed(1)}px">${deg(h.temp)}</b>`)}</div>
      <svg class="line" width="${n * wide}" height="50" aria-hidden="true"><path d="${f.hours.map((h, i) => `${i ? 'L' : 'M'}${(i + 0.5) * wide} ${y(h.temp).toFixed(1)}`).join('')}"/></svg>
      <div class="hrow wet">${f.hours.map(h => html`<span title="${pct(h.chance / 100)} chance of rain"><i style="height:${Math.max(2, h.chance * 0.34)}px"></i><small class="m">${h.chance >= 5 ? pct(h.chance / 100) : ''}</small></span>`)}</div></div></div>
      <p class="m legend"><i></i>Chance of rain</p>
      <h3>Next ${f.days.length} days</h3><div class="ten">${f.days.map((x, i) => html`<div><b>${i ? new Date(x.date + 'T12:00').toLocaleDateString([], { weekday: 'short' }) : 'Today'}</b><span title="${sky(x.code)[1]}">${ic(sky(x.code)[0])}</span><span class="m wetday">${x.chance >= 5 ? pct(x.chance / 100) : ''}</span><span class="m">${deg(x.low)}</span><span class="range"><i style="left:${((x.low - least) / (most - least)) * 100}%;right:${100 - ((x.high - least) / (most - least)) * 100}%"></i></span><b>${deg(x.high)}</b></div>`)}</div>
      ${down > up && html`<h3>Sun</h3><div class="sunbar" style="background:linear-gradient(90deg,${daylight(up, down, p)})"><i style="left:${p(m)}"></i></div><div class="ends"><span>${ic('rise')}${clockAt(up)}</span><span class="m">${Math.floor((down - up) / 60)} hr ${(down - up) % 60} min of daylight</span><span>${ic('set')}${clockAt(down)}</span></div>`}
      <div class="facts">${fact('Wind', `${wind} ${unit}`, `From ${['N', 'NE', 'E', 'SE', 'S', 'SW', 'W', 'NW'][Math.round(f.from / 45) % 8]}, gusts ${speed(f.gusts)[0]}`)}${fact('Humidity', pct(f.humid / 100))}${fact('UV index', String(Math.round(day.uv)), uvName(day.uv))}${fact('Rain today', rainfall(day.rain), day.chance ? `${pct(day.chance / 100)} chance` : '')}</div>
      <p class="m from">Forecast by <a href="https://open-meteo.com" target="_blank" rel="noopener">Open-Meteo</a></p>`,
    )
  }
  redraw()
  return redraw
}

// Calendar

/** Weeks counted the way the first day of the week goes with: from the first Thursday, or from January 1. */
function weekOf(x: Date) {
  if (firstDay() !== 1) return Math.ceil((dayOf(x) + ((new Date(x.getFullYear(), 0, 1).getDay() - firstDay() + 7) % 7) + 1) / 7)
  const thursday = midnight(x, 3 - ((x.getDay() + 6) % 7))
  return Math.floor(dayOf(thursday) / 7) + 1
}
const calendar: View = el => {
  let shown = midnight(),
    picked = midnight()
  const redraw = () => {
    const y = shown.getFullYear(),
      m = shown.getMonth(),
      first = midnight(new Date(y, m, 1), -((new Date(y, m, 1).getDay() - firstDay() + 7) % 7)),
      now = midnight(),
      away = Math.round((picked.getTime() - now.getTime()) / 86400000)
    draw(
      el,
      html`<div class="xbar"><b class="num">${shown.toLocaleDateString([], { month: 'long' })} <span class="m">${y}</span></b><button class="xb" id="xnow">Today</button><button class="xi" id="xprev" aria-label="Previous month">${ic('left')}</button><button class="xi" id="xnext" aria-label="Next month">${ic('right')}</button></div>
      <div class="cal"><small class="m" title="Week">Wk</small>${times(7, i => html`<small class="m">${midnight(first, i).toLocaleDateString([], { weekday: 'short' })}</small>`)}${times(
        6, // always, so the panel stays the same height
        r => [
          html`<small class="m wk">${weekOf(midnight(first, r * 7))}</small>`,
          ...times(7, i => {
            const x = midnight(first, r * 7 + i),
              k = dayKey(x)
            return html`<button data-day="${k}" id="cal-${k}" class="${x.getMonth() !== m && 'other'} ${k === dayKey(now) && 'today'}" aria-pressed="${k === dayKey(picked)}" aria-label="${x.toLocaleDateString([], { dateStyle: 'full' })}" ${k === dayKey(now) && raw('aria-current="date"')}>${x.getDate()}</button>`
          }),
        ],
      )}</div>
      <div class="facts three">${fact(picked.toLocaleDateString([], { weekday: 'long' }), picked.toLocaleDateString([], { month: 'short', day: 'numeric' }), !away ? 'Today' : away > 0 ? `In ${plural(away, 'day')}` : `${plural(-away, 'day')} ago`)}${fact('Week', String(weekOf(picked)))}${fact('Day', String(dayOf(picked) + 1), `of ${daysOf(picked.getFullYear())}`)}</div>`,
    )
    const go = (to: Date) => () => {
      shown = to
      redraw()
    }
    $('#xprev', el).onclick = go(new Date(y, m - 1, 1))
    $('#xnext', el).onclick = go(new Date(y, m + 1, 1))
    $('#xnow', el).onclick = () => {
      picked = midnight()
      go(midnight())()
    }
    $$('[data-day]', el).forEach(b => {
      const x = dateOf(b.dataset.day!)
      b.onclick = () => {
        picked = x
        go(x)()
      }
      b.onkeydown = e => {
        const by = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -7, ArrowDown: 7 }[e.key]
        if (!by) return
        e.preventDefault()
        picked = midnight(x, by)
        go(picked)()
        $('#cal-' + dayKey(picked), el).focus()
      }
    })
  }
  redraw()
}

// Timer

const timer: View = (el, w) => {
  const size = () => (w.minutes || 5) * 60000
  const redraw = () => {
    draw(
      el,
      html`<div class="big"><svg viewBox="0 0 100 100" aria-hidden="true"></svg><b class="num" role="timer"></b></div>
      <div class="go"><button class="xb" id="xreset" ${!w.ends && !w.left && raw('disabled')}>${ic('reset')}Reset</button><button class="xb main" id="xgo">${ic(w.ends ? 'pause' : 'play')}${w.ends ? 'Pause' : (w.left ?? 0) % 60000 ? 'Resume' : 'Start'}</button><button class="xb" id="xplus">${ic('plus')}1 min</button></div>
      <div class="presets" role="group" aria-label="Length">${[1, 3, 5, 10, 15, 25, 45, 60].map(n => html`<button data-min="${n}" id="min-${n}" aria-pressed="${n === (w.minutes || 5)}">${n} min</button>`)}</div>`,
    )
    $('#xgo', el).onclick = () => {
      toggleTimer(w)
      redraw()
    }
    $('#xreset', el).onclick = () => {
      delete w.ends
      delete w.left
      keep(w)
      redraw()
    }
    $('#xplus', el).onclick = () => {
      if (w.ends) w.ends += 60000
      else w.left = leftOf(w) + 60000
      keep(w)
      redraw()
    }
    $$('[data-min]', el).forEach(
      b =>
        (b.onclick = () => {
          w.minutes = Number(b.dataset.min)
          delete w.ends
          delete w.left
          keep(w)
          redraw()
        }),
    )
    count()
  }
  let ran = !!w.ends
  const count = () => {
    if (ran !== !!w.ends) {
      ran = !!w.ends // it finished
      return redraw()
    }
    const left = leftOf(w)
    $('.num', el).textContent = clockOf(Math.ceil(left / 1000))
    put($('svg', el), ring(46, left / size(), 5, 'r1'))
  }
  redraw()
  tick = window.setInterval(count, 200)
}

// Clock

const clock: View = (el, w) => {
  let ahead = 0
  const zones = w.style === 'world' ? (w.zones?.length ? w.zones : worldly) : ['', w.zone!]
  if (!zones.includes('')) zones.unshift('')
  const redraw = () => {
    const now = new Date(Date.now() + ahead * 60000)
    draw(
      el,
      html`<div class="cities">${[...new Set(['', ...zones])].map(z => {
        const x = z ? new Date(now.toLocaleString('en-US', { timeZone: z })) : now,
          far = Math.round((x.getTime() - now.getTime()) / 900000) / 4,
          days = Math.round((midnight(x).getTime() - midnight(now).getTime()) / 86400000),
          light = x.getHours() >= 6 && x.getHours() < 18
        return html`<div><span class="orb ${light && 'light'}">${ic(light ? 'sun' : 'moon')}</span><span><b>${z ? cityOf(z) : 'Local time'}</b><span class="m">${days ? (days > 0 ? 'Tomorrow' : 'Yesterday') : 'Today'}${z && (far ? `, ${Math.abs(far)} hr ${far > 0 ? 'ahead' : 'behind'}` : ', same time')}</span></span><b class="num">${timeOf(x)}</b></div>`
      })}</div>
      <div class="xbar later"><label for="xlater"><b>${ahead ? `In ${ahead >= 60 ? Math.floor(ahead / 60) + ' hr ' : ''}${ahead % 60 ? (ahead % 60) + ' min' : ''}` : 'Now'}</b></label>${ahead > 0 && html`<button class="xb" id="xnow">Reset</button>`}</div>`,
    )
    const reset = maybe('#xnow', el)
    if (reset)
      reset.onclick = () => {
        ahead = 0
        slide.value = '0'
        redraw()
      }
  }
  const slide = document.createElement('input')
  Object.assign(slide, { type: 'range', id: 'xlater', min: '0', max: '1440', step: '15', value: '0' })
  const inner = document.createElement('div')
  el.append(inner, slide)
  el = inner
  slide.oninput = () => {
    ahead = Number(slide.value)
    redraw()
  }
  redraw()
  return redraw
}

// Countdown

const countdown: View = (el, w) => {
  const redraw = () => {
    const now = midnight(),
      then = dateOf(w.date!),
      days = Math.round((then.getTime() - now.getTime()) / 86400000),
      n = Math.abs(days),
      from = w.from ? dateOf(w.from) : undefined,
      all = from ? Math.round((then.getTime() - from.getTime()) / 86400000) : 0,
      work = n < 4000 ? times(n, i => midnight(now, days > 0 ? i + 1 : -i).getDay()).filter(x => x % 6).length : 0,
      weeks = Math.floor(n / 7)
    draw(
      el,
      html`<div class="current"><b class="num">${days ? n.toLocaleString() : 'Today'}</b>${days ? html`<span><b>${n === 1 ? 'day' : 'days'} ${days > 0 ? 'left' : 'ago'}</b><span class="m">${then.toLocaleDateString([], { dateStyle: 'full' })}</span></span>` : html`<span class="m">${then.toLocaleDateString([], { dateStyle: 'full' })}</span>`}</div>
      ${days > 0 && all > 0 && html`<div class="bar tall">${dissolve(countShare(w), 140, 8)}</div><div class="ends"><span class="m">${from!.toLocaleDateString([], { month: 'short', day: 'numeric' })}</span><span class="m">${pct(Math.max(0, all - days) / all)}</span><span class="m">${then.toLocaleDateString([], { month: 'short', day: 'numeric' })}</span></div>`}
      ${n > 0 && html`<div class="facts three">${fact('Weeks', String(weeks), n % 7 ? `and ${plural(n % 7, 'day')}` : '')}${work > 0 && fact('Weekdays', work.toLocaleString())}${fact('Hours', (n * 24).toLocaleString())}</div>`}`,
    )
  }
  redraw()
  return redraw
}

// Moon, planets and events

const astronomy: View = (el, w) => {
  let tab = w.style === 'planets' || w.style === 'events' ? w.style : 'moon',
    ahead = 0, // days, for the planets
    shown = midnight(),
    picked = 0 // a day's noon, or 0 for now
  const tabs = [
    ['moon', 'Moon'],
    ['planets', 'Planets'],
    ['events', 'Events'],
  ] as const
  // The maps' license asks for this, and NASA likes to be named.
  const credit = (href: string, name: string) => html`<a href="${href}" target="_blank" rel="noopener">${name}</a>`,
    nasa = credit('https://images.nasa.gov', 'NASA'),
    maps = credit('https://www.solarsystemscope.com/textures/', 'Solar System Scope')
  const theMoon = () => {
    const t = picked || Date.now(),
      p = phase(t),
      y = shown.getFullYear(),
      m = shown.getMonth(),
      first = midnight(new Date(y, m, 1), -((new Date(y, m, 1).getDay() - firstDay() + 7) % 7)),
      now = dayKey(new Date()),
      next = quarters(Date.now(), 4)
    return html`<div class="lunar"><div class="disc">${moonAt(p, isSouth(w))}</div><div><b class="num">${phaseName(p)}</b><span class="m">${pct(litAt(t))} lit</span><span class="m">${picked ? new Date(picked).toLocaleDateString([], { weekday: 'long', month: 'short', day: 'numeric' }) : 'Now'}</span></div></div>
      <div class="xbar"><b>${shown.toLocaleDateString([], { month: 'long', year: 'numeric' })}</b><button class="xb" id="xnow">Today</button><button class="xi" id="xprev" aria-label="Previous month">${ic('left')}</button><button class="xi" id="xnext" aria-label="Next month">${ic('right')}</button></div>
      <div class="lunes">${times(7, i => html`<small class="m">${midnight(first, i).toLocaleDateString([], { weekday: 'narrow' })}</small>`)}${times(42, i => {
        const x = midnight(first, i),
          k = dayKey(x),
          noon = x.getTime() + 43200000
        return html`<button data-noon="${noon}" id="lune-${k}" class="${x.getMonth() !== m && 'other'} ${k === now && 'now'}" aria-pressed="${picked ? noon === picked : k === now}" aria-label="${x.toLocaleDateString([], { dateStyle: 'medium' })}, ${phaseName(phase(noon))}">${moonAt(phase(noon), isSouth(w), 72)}<small>${x.getDate()}</small></button>`
      })}</div>
      <div class="facts four">${next.map(({ q, at }) => fact(quarterNames[q]!, new Date(at).toLocaleDateString([], { month: 'short', day: 'numeric' }), timeOf(new Date(at))))}</div>`
  }
  const thePlanets = () => {
    const t = Date.now() + ahead * 86400000
    return html`<div class="space">${orrery(t)}</div>
      <div class="xbar later"><label for="xlater"><b>${new Date(t).toLocaleDateString([], { month: 'long', day: 'numeric', year: 'numeric' })}</b></label><button class="xb" id="xnow" ${!ahead && raw('disabled')}>Today</button></div>
      <h3>Visible without a telescope</h3><div class="lines">${sights(t).map(s => html`<div class="${s.when.startsWith('Too') && 'off'}">${globe(s.name)}<b>${s.name}</b><span class="m">${s.when}</span></div>`)}</div>`
  }
  const theEvents = () => {
    const spot = spotOf(w),
      all = skyEvents(w),
      [next, ...later] = all.filter(e => e.seen),
      other = all.filter(e => !e.seen),
      date = (t: number) => new Date(t).toLocaleDateString([], { month: 'short', day: 'numeric' }),
      list = (l: typeof all) =>
        html`<div class="skylist">${l.map(e => html`<div>${scene(e)}<span><b>${e.name}</b>${e.detail && html`<span class="m">${e.detail}</span>`}</span><span>${date(e.at)}<span class="m">${inDays(e.at)}</span></span></div>`)}</div>`
    const months = Map.groupBy(later, e => new Date(e.at).toLocaleDateString([], { month: 'long', year: 'numeric' }))
    return html`<div class="xbar from"><b class="cut">${spot ? `Visible from ${spot.name}` : 'Coming up'}</b><button class="xb" id="xplace">${ic('pin')}${spot ? 'Change' : 'Set location'}</button></div>
      <div class="space first">${scene(next!)}<div><b class="num">${next!.name}</b>${next!.detail && html`<span class="m">${next!.detail}</span>`}<span class="m">${date(next!.at)}, ${inDays(next!.at).toLowerCase()}</span></div></div>
      ${[...months].map(([m, l]) => html`<h3>${m}</h3>${list(l)}`)}
      ${other.length > 0 && html`<h3>Not visible from ${spot!.name}</h3><div class="unseen-here">${list(other)}</div>`}`
  }
  const slide = document.createElement('input'),
    inner = document.createElement('div')
  Object.assign(slide, { type: 'range', id: 'xlater', min: '0', max: '730', step: '1', value: '0' })
  el.append(inner)
  const redraw = () => {
    draw(
      inner,
      html`<div class="xseg" role="group" aria-label="View">${tabs.map(([k, t]) => html`<button data-tab="${k}" id="tab-${k}" aria-pressed="${k === tab}">${t}</button>`)}</div><div class="sky">${tab === 'moon' ? theMoon() : tab === 'planets' ? thePlanets() : theEvents()}</div><p class="m from">Images: ${tab !== 'planets' && nasa}${tab === 'events' && ', '}${tab !== 'moon' && maps}</p>`,
    )
    $$('[data-tab]', inner).forEach(
      b =>
        (b.onclick = () => {
          tab = b.dataset.tab as typeof tab
          redraw()
        }),
    )
    const now = maybe('#xnow', inner)
    if (tab === 'planets') {
      $('.later', inner).after(slide)
      now!.onclick = () => {
        ahead = 0
        slide.value = '0'
        redraw()
      }
    } else if (tab === 'events') {
      // The editor is where it's set.
      $('#xplace', inner).onclick = () => $('#xedit', d).click()
    } else {
      const turn = (by: number) => () => {
        shown = new Date(shown.getFullYear(), shown.getMonth() + by, 1)
        redraw()
      }
      $('#xprev', inner).onclick = turn(-1)
      $('#xnext', inner).onclick = turn(1)
      now!.onclick = () => {
        picked = 0
        shown = midnight()
        redraw()
      }
      $$('[data-noon]', inner).forEach(
        b =>
          (b.onclick = () => {
            picked = Number(b.dataset.noon)
            redraw()
          }),
      )
    }
  }
  slide.oninput = () => {
    ahead = Number(slide.value)
    const t = Date.now() + ahead * 86400000
    // Only what changes, so the slider being held stays where it is.
    $('.later b', inner).textContent = new Date(t).toLocaleDateString([], { month: 'long', day: 'numeric', year: 'numeric' })
    $<HTMLButtonElement>('#xnow', inner).disabled = !ahead
    put($('.orrery', inner), raw(String(orrery(t)).replace(/^<div[^>]*>|<\/div>$/g, '')))
    const seen = sights(t)
    $$('.lines .m', inner).forEach((m, i) => (m.textContent = seen[i]!.when))
  }
  redraw()
  return () => tab === 'planets' || redraw()
}

// Status

const status: View = el => {
  const redraw = () => {
    const { got, failed } = live<Record<string, number[]>>('/api/status', 1)
    if (!got) return draw(el, html`<p class="m">${failed ? "Couldn't check your apps" : 'Checking your apps'}</p>`)
    const l = state.apps.filter(a => got[a.id]?.length).map(a => ({ a, ms: got[a.id]! })),
      down = l.filter(x => x.ms.at(-1)! < 0),
      up = l.filter(x => !down.includes(x)),
      mean = Math.round(up.reduce((t, x) => t + x.ms.at(-1)!, 0) / Math.max(1, up.length))
    draw(
      el,
      html`<div class="facts three">${fact('Online', `${up.length} of ${l.length}`)}${fact('Down', String(down.length))}${fact('Average response', up.length ? mean + ' ms' : 'None')}</div>
      <div class="lines">${[...down, ...up].map(({ a, ms }) => {
        const top = Math.max(50, ...ms)
        return html`<div>${face(a, true)}<b class="cut">${a.name}</b><span class="spark" aria-hidden="true">${ms.map(v => html`<i class="${v < 0 && 'bad'}" style="height:${v < 0 ? 100 : Math.max(8, (v / top) * 100)}%"></i>`)}</span><span class="m ${ms.at(-1)! < 0 && 'bad'}">${ms.at(-1)! < 0 ? 'Down' : ms.at(-1) + ' ms'}</span></div>`
      })}</div>`,
    )
  }
  redraw()
  return redraw
}

// Apps

const app: View = (el, w) => {
  let drawn: Metric[] | undefined
  const redraw = () => {
    const { got, failed } = statsOf(w.app!)
    if (got && got === drawn) return
    drawn = got
    if (!got) return draw(el, html`<p class="m">${failed ? "Couldn't get data" : 'Loading'}</p>`)
    if (!got.length) return draw(el, html`<p class="m">No values yet</p>`)
    const of = (...t: Metric['type'][]) => got.filter(m => t.includes(m.type)),
      series = of('series')
    draw(
      el,
      html`${
        of('number', 'text').length > 0 &&
        html`<div class="facts">${of('number', 'text').map(m => {
          const share = shareOf(m),
            [n, u] = amount(m.value ?? 0, m.unit)
          return html`<div class="fact"><span class="m">${m.name}</span><b>${m.type === 'text' ? m.text : html`${n}<small>${u === '%' || u === '°' ? u : u && ' ' + u}${m.of && ` of ${count(m.of)}`}</small>`}</b>${share !== undefined && html`<span class="bar"><i style="width:${Math.min(100, share * 100)}%"></i></span>`}</div>`
        })}</div>`
      }
      ${series.map((m, i) => {
        const l = fewer(m.points ?? [], 120),
          top = Math.max(1e-9, ...l) * 1.08,
          line = l.map((v, i) => `${i ? 'L' : 'M'}${((i / Math.max(1, l.length - 1)) * 600).toFixed(1)} ${(120 - (v / top) * 118).toFixed(1)}`).join('')
        return html`<h3>${m.name}<b>${brief(m)}</b></h3><div class="series" data-n="${i}"><svg viewBox="0 0 600 120" preserveAspectRatio="none" role="img" aria-label="${m.name}, highest ${written(Math.max(0, ...l), m.unit)}"><path class="under" d="${line}V120H0Z"/><path class="line" d="${line}"/></svg><small class="m">${written(Math.max(0, ...l), m.unit)}</small><i class="cross" hidden></i><span class="tip" hidden></span></div>`
      })}
      ${of('list').map(m => {
        const most = m.unit === '%' ? 100 : Math.max(1e-9, ...(m.items ?? []).map(i => i.value ?? 0))
        return html`<h3>${m.name}</h3>${m.items?.length ? html`<div class="lines">${m.items.map(i => html`<div>${i.up !== undefined && html`<i class="led ${!i.up && (m.id === 'playing' ? 'idle' : 'bad')}" title="${i.up ? 'On' : m.id === 'playing' ? 'Paused' : 'Off'}"></i>`}<b class="cut">${i.name}</b>${i.value !== undefined && m.unit !== '°' && html`<span class="bar"><i style="width:${Math.min(100, (i.value / most) * 100).toFixed(1)}%"></i></span>`}<span class="m cut">${i.value !== undefined ? written(i.value, m.unit) : i.text}</span></div>`)}</div>` : html`<p class="m">None</p>`}`
      })}`,
    )
    $$('.series', el).forEach(s => {
      const m = series[Number(s.dataset.n)]!,
        l = fewer(m.points ?? [], 120),
        top = Math.max(1e-9, ...l) * 1.08,
        tip = $('.tip', s),
        cross = $('.cross', s)
      s.onpointermove = e => {
        const r = s.getBoundingClientRect(),
          at = Math.round(Math.min(1, Math.max(0, (e.clientX - r.left) / r.width)) * (l.length - 1)),
          x = (at / Math.max(1, l.length - 1)) * 100
        if (l[at] === undefined) return
        tip.hidden = cross.hidden = false
        tip.textContent = written(l[at], m.unit)
        tip.style.left = `clamp(30px, ${x}%, calc(100% - 30px))`
        cross.style.left = x + '%'
        cross.style.setProperty('--y', 100 - (l[at] / top) * 98 + '%')
      }
      s.onpointerleave = () => (tip.hidden = cross.hidden = true)
    })
  }
  redraw()
  return redraw
}

const views: Partial<Record<Widget['kind'], View>> = { note, tracker, weather, calendar, timer, clock, countdown, moon: astronomy, status, app }
