import { api } from './api'
import { everyMinute, timeOf } from './bits'
import { digits } from './clocks'
import { fine } from './digits'
import { dialog, foot, row, toggle } from './dialog'
import { onSubmit } from './gate'
import { clockDefaults, look, saveLook } from './look'
import type { Clock } from './types'
import { $, $$, Html, err, html, input, put } from './ui'

// The clock and date at the top of the launcher.

export const clock = () => timeOf(new Date()).replace(/\s?[AP]\.?M\.?/i, '')

/** Weight goes from few dots to many, which the digits use for curves. Roundness goes from squares to circles. */
const dots = (time: string, c: Clock) => {
  const w = c.weight || 500,
    [n, r]: [1 | 2 | 3, number] =
      w < 550 ? [1, 0.26 + ((w - 100) / 440) * 0.13] : w < 750 ? [2, 0.4 + ((w - 550) / 200) * 0.03] : [3, 0.41 + ((w - 750) / 150) * 0.02],
    size = ((r * 2) / n).toFixed(3),
    round = (((r / n) * Math.min(c.round, 90)) / 90).toFixed(3)
  const on: [number, number][] = []
  let x = 0
  /** One dot, by its column and row in the fine grid. */
  const dot = (col: number, row: number) => on.push([x + (col + 0.5 - r) / n, (row + 0.5 - r) / n])
  for (const ch of time) {
    if (/\d/.test(ch)) {
      if (n === 1) [...digits[Number(ch)]!].forEach((row, y) => [0, 1, 2].forEach(c => (Number(row) >> (2 - c)) & 1 && dot(c, y)))
      else fine[n][Number(ch)]!.split(' ').forEach((row, y) => [...row].forEach((v, c) => v === '#' && dot(c, y)))
      x += 4
    } else {
      for (let i = 0; i < n * n; i++) [n, 3 * n].forEach(y => dot(i % n, y + Math.floor(i / n)))
      x += 2
    }
  }
  return html`<svg viewBox="0 0 ${x - 1} 5" style="aspect-ratio:${x - 1}/5" aria-hidden="true">${on.map(([x, y]) => html`<rect x="${x.toFixed(3)}" y="${y.toFixed(3)}" width="${size}" height="${size}" rx="${round}"/>`)}</svg>`
}
/** An edge is what's left of the numbers when they're moved a little and taken away. */
const edge = (id: string, dx: number, dy: number, soft: number, light: number, color = '#fff') =>
  html`<filter id="${id}" x="-20" y="-20" width="700" height="140" filterUnits="userSpaceOnUse"><feOffset in="SourceAlpha" dx="${dx}" dy="${dy}"/><feGaussianBlur stdDeviation="${soft}" result="b"/><feFlood flood-color="${color}" flood-opacity="${light}"/><feComposite in2="SourceAlpha" operator="in"/><feComposite in2="b" operator="out"/></filter>`
let count = 0
/** Blurred wallpaper cut to the shape of the numbers, and the light on them. It's all live text, so it follows every setting at once. */
const glass = (time: string, c: Clock) => {
  const id = `glass${++count}-`,
    // How far down the numbers stand, for each font.
    base = c.font === 'serif' ? 0.735 : 0.864,
    text = (of: string, more = html``) => html`<text y="${base * 100}" ${of && html`filter="url(#${id}${of})"`} ${more}>${time}</text>`
  return html`<span class="pane" style="clip-path:url(#${id}cut)">${time}</span><svg class="shine" viewBox="0 0 100 100" aria-hidden="true"><defs><clipPath id="${id}cut"><text class="cut" y="${base}em">${time}</text></clipPath>
    <linearGradient id="${id}fill" x1="0" y1="0" x2=".25" y2="1"><stop offset=".1" stop-color="#fff" stop-opacity=".5"/><stop offset=".5" stop-color="#fff" stop-opacity=".08"/><stop offset=".95" stop-color="#fff" stop-opacity=".26"/></linearGradient>
    <filter id="${id}shade" x="-20" y="-20" width="700" height="140" filterUnits="userSpaceOnUse"><feOffset in="SourceAlpha" dy="3"/><feGaussianBlur stdDeviation="4.5"/><feComposite in2="SourceAlpha" operator="out"/></filter>${edge(id + 'deep', 0, -3, 3.5, 0.3, '#000')}${edge(id + 'top', 1.3, 1.7, 0.6, 1)}${edge(id + 'low', -1.1, -1.4, 0.7, 0.75)}</defs>
    ${text('shade', html`opacity=".42"`)}${text('', html`fill="url(#${id}fill)"`)}${['deep', 'top', 'low'].map(f => text(f))}</svg>`
}
const inside = (c: Clock): Html => {
  const time = clock()
  if (c.style === 'dots') return dots(time, c)
  if (c.style === 'glass') return glass(time, c)
  return html`${time}`
}
const classOf = (c: Clock) => `clock k-${c.style || 'plain'}`
const css = (c: Clock) =>
  `--cw:${c.weight || 500};--cr:${c.round};--cs:${(c.size || 84) / 84};--cc:${c.color === 'auto' ? 'var(--auto,#fff)' : c.color || '#fff'}${c.font === 'serif' ? ';--cf:Newsreader' : ''}`
const today = () => new Date().toLocaleDateString([], { weekday: 'long', day: 'numeric', month: 'long' })

/** The clock as it's set up. In a preview it can't be clicked. */
export const homeClock = (still = false) => {
  const c = look.clock
  if (look.hideClock) return html``
  const at = html`class="${classOf(c)}" style="${css(c)}"`
  return html`<div class="when ${c.date === 'above' && 'above'} ${c.color === 'auto' && 'auto'}">${still ? html`<div ${at}>${inside(c)}</div>` : html`<button ${at} aria-label="Edit clock" title="Edit clock">${inside(c)}</button>`}${c.date !== 'none' && html`<p class="date">${today()}</p>`}</div>`
}
/** Changes a clock that's already there. */
function dress(el: HTMLElement, c: Clock) {
  put(el, inside(c))
  el.className = classOf(c)
  el.setAttribute('style', css(c))
}
const wear = () => $$('.when .clock').forEach(el => dress(el, look.clock))
let shown = ''
everyMinute(() => {
  const now = clock() + today()
  if (now === shown) return
  shown = now
  wear()
  $$('.when .date').forEach(el => (el.textContent = today()))
})

const faces: [Clock['style'], string][] = [
  ['', 'Solid'],
  ['glass', 'Glass'],
  ['outline', 'Outline'],
  ['dots', 'Dots'],
]
const colors: [string, string][] = [
  ['', 'White'],
  ['auto', 'Match wallpaper'],
  ['#ffe08a', 'Yellow'],
  ['#ffb38a', 'Peach'],
  ['#ff9eb5', 'Pink'],
  ['#c9b6ff', 'Lavender'],
  ['#9fd0ff', 'Sky'],
  ['#a8ecc4', 'Mint'],
  ['#15171c', 'Black'],
]

/** When the clock was last changed, so leaving right after doesn't lose it. */
let edited = 0
addEventListener('pagehide', () => Date.now() - edited < 2000 && void api('PUT', '/api/prefs', look).catch(() => {}))

/** Changes show on the launcher and are kept right away. Only Cancel puts everything back. */
export function editClock(redraw: () => void) {
  const was = { clock: look.clock, hideClock: look.hideClock }
  const c = (look.clock = { ...look.clock })
  const dial = (name: string, key: 'size' | 'weight' | 'round', min: number, max: number, step: number) =>
    html`<label class="row"><span><b>${name}</b></span><input type="range" data-dial="${key}" min="${min}" max="${max}" step="${step}" value="${c[key]}"></label>`
  const seg = (name: string, key: 'date' | 'font', list: [string, string][]) =>
    row(
      name,
      false,
      html`<div class="seg" role="group" aria-label="${name}">${list.map(([v, t]) => html`<button type="button" data-set="${key}" value="${v}">${t}</button>`)}</div>`,
    )
  const d = dialog(
    'Edit clock',
    html`<form class="clockform"><div class="stage" role="group" aria-label="Style"></div><div class="gside">${err}<div class="rows">${toggle('show', !look.hideClock, 'Show clock')}
    ${row('Color', false, html`<div class="swatches" role="group" aria-label="Color">${colors.map(([v, t]) => html`<button type="button" class="sw ${v === 'auto' && 'match'}" style="--bg:${v || '#fff'}" data-color="${v}" aria-label="${t}" title="${t}"></button>`)}<label class="sw any" title="Custom color"><input type="color" name="any" aria-label="Custom color" value="${c.color.startsWith('#') ? c.color : '#ffffff'}"></label></div>`)}
    ${dial('Size', 'size', 48, 180, 2)}<div id="type">${seg('Font', 'font', [
      ['', 'Sans'],
      ['serif', 'Serif'],
    ])}${dial('Weight', 'weight', 100, 900, 10)}${dial('Roundness', 'round', 0, 100, 1)}</div>
    ${seg('Date', 'date', [
      ['', 'Below'],
      ['above', 'Above'],
      ['none', 'Hidden'],
    ])}</div></div>${foot(html`<button type="button" class="btn left" id="reset">Reset</button><button type="button" class="btn" id="undo">Cancel</button><button class="btn pri">Done</button>`)}</form>`,
  )
  d.classList.add('wide', 'one')
  const form = $<HTMLFormElement>('form', d),
    show = input(form, 'show'),
    any = input(form, 'any'),
    dials = $$<HTMLInputElement>('[data-dial]', d)
  const paint = () => {
    const drawn = $$('[data-face]', d)
    drawn.forEach(b => {
      const style = b.dataset.face as Clock['style']
      b.setAttribute('aria-pressed', String(style === c.style))
      dress(b.querySelector<HTMLElement>('.clock')!, { ...c, style, size: 84 })
    })
    if (!drawn.length)
      put(
        $('.stage', d),
        faces.map(
          ([style, name]) =>
            html`<button type="button" data-face="${style}" aria-pressed="${style === c.style}"><span class="${classOf({ ...c, style })}" style="${css({ ...c, style, size: 84 })}">${inside({ ...c, style })}</span><span>${name}</span></button>`,
        ),
      )
    if (!drawn.length)
      $$('[data-face]', d).forEach(
        b =>
          (b.onclick = () => {
            c.style = b.dataset.face as Clock['style']
            change()
          }),
      )
    const own = !colors.some(x => x[0] === c.color)
    $$('[data-color]', d).forEach(b => b.setAttribute('aria-pressed', String(b.dataset.color === c.color)))
    $('.any', d).classList.toggle('on', own)
    $$<HTMLButtonElement>('[data-set]', d).forEach(b => b.setAttribute('aria-pressed', String(c[b.dataset.set as 'date' | 'font'] === b.value)))
    // What the style has no use for stays in its place, so nothing moves.
    const dotted = c.style === 'dots'
    $('[data-set=font]', d).closest<HTMLElement>('.row')!.inert = dotted
    $('[data-dial=round]', d).closest<HTMLElement>('.row')!.inert = c.font === 'serif' && !dotted
    show.checked = !look.hideClock
    dials.forEach(i => (i.value = String(c[i.dataset.dial as 'size'])))
  }
  const change = (inPlace = false) => {
    edited = Date.now()
    saveLook()
    paint()
    if (inPlace) wear()
    else redraw()
  }
  show.onchange = () => {
    look.hideClock = !show.checked
    change()
  }
  dials.forEach(
    i =>
      (i.oninput = () => {
        c[i.dataset.dial as 'size'] = Number(i.value)
        change(true)
      }),
  )
  any.oninput = () => {
    c.color = any.value
    change()
  }
  $$('[data-color]', d).forEach(
    b =>
      (b.onclick = () => {
        c.color = b.dataset.color!
        change()
      }),
  )
  $$<HTMLButtonElement>('[data-set]', d).forEach(
    b =>
      (b.onclick = () => {
        Object.assign(c, { [b.dataset.set!]: b.value })
        change(b.dataset.set === 'font')
      }),
  )
  $('#reset', d).onclick = () => {
    Object.assign(c, clockDefaults)
    look.hideClock = false
    change()
  }
  $('#undo', d).onclick = () => {
    Object.assign(look, was)
    edited = Date.now()
    saveLook()
    redraw()
    d.close()
  }
  onSubmit(form, () => d.close())
  d.addEventListener('close', () => d.classList.remove('wide', 'one'), { once: true })
  paint()
}
