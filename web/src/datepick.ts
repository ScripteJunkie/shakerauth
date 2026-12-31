import { dayKey, firstDay, midnight, times } from './bits'
import { $, $$, html, ic, put } from './ui'

const dateOf = (s: string) => {
  const [y, m, d] = s.split('-').map(Number)
  return new Date(y!, m! - 1, d)
}
/** A calendar to choose a date from. It's always six weeks high, so nothing under it moves. */
export function datePicker(el: HTMLElement, value: string | undefined, label: string, chosen: (day: string) => void) {
  let picked = value,
    at = value ? dateOf(value) : midnight()
  // Only the days are drawn again. A phone reopens a list that's replaced while it's in use.
  put(
    el,
    html`<div class="dph"><select class="in" aria-label="Month">${times(12, i => html`<option value="${i}">${new Date(2023, i, 1).toLocaleDateString([], { month: 'long' })}</option>`)}</select><input class="in" type="number" min="1900" max="2199" aria-label="Year"><button type="button" class="iconbtn" data-by="-1" aria-label="Previous month">${ic('left')}</button><button type="button" class="iconbtn" data-by="1" aria-label="Next month">${ic('right')}</button></div><div class="dpd"></div>`,
  )
  const days = $('.dpd', el),
    month = $<HTMLSelectElement>('select', el),
    year = $<HTMLInputElement>('input', el)
  const show = (y: number, m: number) => {
    at = new Date(y, m, Math.min(at.getDate(), new Date(y, m + 1, 0).getDate()))
    redraw()
  }
  const typed = () => show(Math.min(2199, Math.max(1900, Math.round(Number(year.value)) || at.getFullYear())), at.getMonth())
  month.onchange = () => show(at.getFullYear(), Number(month.value))
  year.onchange = typed
  year.onkeydown = e => {
    if (e.key !== 'Enter') return
    e.preventDefault() // it would send the form
    typed()
  }
  $$('[data-by]', el).forEach(b => (b.onclick = () => show(at.getFullYear(), at.getMonth() + Number(b.dataset.by))))
  const redraw = (focus = '') => {
    const y = at.getFullYear(),
      m = at.getMonth(),
      first = midnight(new Date(y, m, 1), -((new Date(y, m, 1).getDay() - firstDay() + 7) % 7)),
      now = dayKey(new Date()),
      // One of them can be reached with Tab, and the arrow keys go from there.
      tab = dayKey(at)
    month.value = String(m)
    year.value = String(y)
    put(
      days,
      html`<div class="dpg" role="group" aria-label="${label}">${times(7, i => html`<small aria-hidden="true">${midnight(first, i).toLocaleDateString([], { weekday: 'narrow' })}</small>`)}${times(
        42,
        i => {
          const x = midnight(first, i),
            k = dayKey(x)
          return html`<button type="button" data-day="${k}" class="${x.getMonth() !== m && 'other'} ${k === now && 'today'}" tabindex="${k === tab ? 0 : -1}" aria-pressed="${k === picked}" aria-label="${x.toLocaleDateString([], { dateStyle: 'full' })}">${x.getDate()}</button>`
        },
      )}</div>`,
    )
    if (focus) $(focus, el).focus({ preventScroll: true })
    $$('[data-day]', el).forEach(b => {
      b.onclick = () => {
        picked = b.dataset.day!
        at = dateOf(picked)
        redraw(`[data-day='${picked}']`)
        chosen(picked)
      }
      b.onkeydown = e => {
        const by = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -7, ArrowDown: 7 }[e.key]
        if (!by) return
        e.preventDefault()
        at = midnight(dateOf(b.dataset.day!), by)
        redraw(`[data-day='${dayKey(at)}']`)
      }
    })
  }
  redraw()
}
