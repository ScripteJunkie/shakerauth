import { beside, dayKey, midnight, narrow, pad, ring, round, ticks, times } from './bits'
import type { Widget } from './types'
import { html, ic } from './ui'

// Widgets that do something when they're tapped.

export const lines = (w: Widget) =>
  (w.text ?? '')
    .split('\n')
    .filter(l => l.trim())
    .map(l => ({ done: /^\[x\] /i.test(l), text: l.replace(/^\[[x ]\] /i, '') }))

export function note(w: Widget) {
  if (w.style === 'list') {
    const l = lines(w).length || !w.sample ? lines(w) : [{ done: true, text: 'Milk' }, { done: false, text: 'Coffee' }, { done: false, text: 'Bread' }] // prettier-ignore
    if (!l.length) return html`<p class="note xl">Add items</p>`
    return html`<div class="list ${w.size === 'medium' && l.length > 5 && 'twocol'}">${l.slice(0, w.size === 'medium' ? 10 : 5).map((x, i) => html`<span class="${x.done && 'done'}"><i data-line="${i}">${x.done && ic('check')}</i><b>${x.text}</b></span>`)}</div>`
  }
  const n = (w.text ?? '').length + 18 * ((w.text ?? '').split('\n').length - 1),
    room = w.size === 'small' ? 1 : 2.2
  return html`<p class="note ${n < 26 * room ? 'xxl' : n < 60 * room ? 'xl' : n < 120 * room ? 'l' : n < 210 * room ? '' : 's'}">${w.text || 'Write a note'}</p>`
}

const sample = [5, 7, 4, 8, 6, 8, 3]
export function tracker(w: Widget) {
  const small = w.size === 'small',
    goal = w.goal || 8,
    now = new Date(),
    shown = !w.log && w.sample,
    on = (back: number) => (shown ? (sample[6 - (back % 7)] ?? 0) : (w.log?.[dayKey(midnight(now, -back))] ?? 0)),
    title = w.text || 'Water',
    add = w.sample
      ? html`<span class="add">${ic('plus')}</span>`
      : html`<button class="add" data-add aria-label="Add one" title="Add one">${ic('plus')}</button>`,
    top = html`<div class="top"><span class="two3"><b class="t cut">${title}</b><span class="m"><b>${on(0)}</b> / ${goal}${w.unit && ' ' + w.unit}</span></span>${add}</div>`
  if (w.style === 'heat') {
    const weeks = small ? 8 : 20,
      skip = 6 - now.getDay()
    return html`${top}<div class="heat" style="--n:${weeks}">${times(weeks * 7, i => {
      const back = weeks * 7 - 1 - i - skip
      return html`<i class="${back < 0 ? 'later' : 'v' + Math.min(4, Math.ceil((on(back) / goal) * 4))}"></i>`
    })}</div>`
  }
  if (w.style === 'rings') {
    if (small)
      return html`${round(
        html`${ring(42, on(0) / goal, 11, 'r1')}<text class="mid" x="50" y="44">${on(0)}/${goal}</text><text class="dim" x="50" y="54">${w.unit || title}</text>`,
        `${title}: ${on(0)} of ${goal}`,
      )}${add}`
    return html`${top}<div class="days">${times(7, i => html`<div class="${i === 6 && 'now'}"><svg viewBox="0 0 100 100" aria-hidden="true">${ring(42, on(6 - i) / goal, 15, 'r1')}<text x="50" y="63">${on(6 - i)}</text></svg><small>${narrow(midnight(now, i - 6).getDay())}</small></div>`)}</div>`
  }
  return html`${top}<div class="pours">${times(7, i => html`<div class="${i === 6 && 'now'}"><span><i style="height:${Math.min(100, (on(6 - i) / goal) * 100)}%"></i></span><small>${narrow(midnight(now, i - 6).getDay())}</small></div>`)}</div>`
}

export const leftOf = (w: Widget) => (w.ends ? Math.max(0, w.ends - Date.now()) : (w.left ?? (w.minutes || 5) * 60000))
/** Seconds as 4:05 or 1:04:05. */
export const clockOf = (s: number) =>
  s >= 3600 ? `${Math.floor(s / 3600)}:${pad(Math.floor(s / 60) % 60)}:${pad(s % 60)}` : `${Math.floor(s / 60)}:${pad(s % 60)}`
export function timer(w: Widget) {
  const all = (w.minutes || 5) * 60000,
    left = leftOf(w),
    s = Math.ceil(left / 1000),
    text = clockOf(s),
    title = w.text || 'Timer',
    button = html`<span class="go" data-go>${ic(w.ends ? 'pause' : 'play')}</span>`,
    small = w.size === 'small'
  if (w.style === 'ring') {
    const face = html`${round(html`${ring(42, left / all, 11, 'r1')}${small && html`<text class="mid" x="50" y="50">${text}</text>`}`, `${title} ${text}`)}${small && html`<span class="under" data-go>${ic(w.ends ? 'pause' : 'play')}</span>`}`
    return small ? face : beside(face, html`<b class="t cut">${title}</b>`, html`<div class="huge">${text}</div>`, button)
  }
  return html`${ticks(small ? 16 : 36, left / all)}<div class="top low"><span class="two3"><b class="t cut">${title}</b><b class="big">${text}</b></span>${button}</div>`
}
