import { $$, html, ic, put } from './ui'

let count = 0
/** A text field with a list of values already in use to choose from. Anything else can still be typed. */
export function suggest(el: HTMLInputElement, values: string[]) {
  if (!values.length) return
  const list = document.createElement('div'),
    sorted = [...values].sort((a, b) => a.localeCompare(b))
  list.id = 'suggest' + ++count
  list.className = 'pop suggest'
  list.popover = 'manual'
  list.setAttribute('role', 'listbox')
  list.setAttribute('aria-label', 'Suggestions')
  // Beside the label, not in it: a click in a label goes to its field.
  ;(el.closest('label') ?? el).after(list)
  el.classList.add('combo')
  el.setAttribute('role', 'combobox')
  el.setAttribute('aria-autocomplete', 'list')
  el.setAttribute('aria-controls', list.id)
  el.setAttribute('aria-expanded', 'false')

  let shown: string[] = [],
    at = -1
  const isOpen = () => list.matches(':popover-open')
  const outside = (e: Event) => list.contains(e.target as Node) || close()
  const close = () => {
    removeEventListener('scroll', outside, true)
    removeEventListener('resize', close)
    if (isOpen()) list.hidePopover()
    el.setAttribute('aria-expanded', 'false')
    el.removeAttribute('aria-activedescendant')
  }
  const mark = (i: number) => {
    at = i
    $$('button', list).forEach((b, n) => b.classList.toggle('on', n === i))
    if (i < 0) el.removeAttribute('aria-activedescendant')
    else el.setAttribute('aria-activedescendant', `${list.id}-${i}`)
  }
  const choose = (v: string) => {
    el.value = v
    close()
  }
  const open = (all: boolean) => {
    const q = el.value.trim().toLowerCase()
    shown = all ? sorted : sorted.filter(v => v.toLowerCase().includes(q))
    if (!shown.length) return close()
    put(
      list,
      shown.map(
        (v, i) =>
          html`<button type="button" class="nav" role="option" tabindex="-1" id="${list.id}-${i}" aria-selected="${v === el.value}"><span>${v}</span>${v === el.value && ic('check')}</button>`,
      ),
    )
    $$('button', list).forEach((b, i) => {
      b.onclick = () => choose(shown[i]!)
      b.onmousemove = () => at !== i && mark(i)
    })
    mark(-1)
    if (!isOpen()) list.showPopover()
    el.setAttribute('aria-expanded', 'true')
    // Under the field, or over it when there's more room there.
    const r = el.getBoundingClientRect(),
      under = innerHeight - r.bottom - 14,
      over = r.top - 14,
      up = under < Math.min(list.scrollHeight + 2, 220) && over > under
    list.style.width = r.width + 'px'
    list.style.left = r.left + 'px'
    list.style.maxHeight = Math.min(244, up ? over : under) + 'px'
    list.style.top = (up ? r.top - 6 - list.offsetHeight : r.bottom + 6) + 'px'
    list.scrollTop = 0
    addEventListener('scroll', outside, true)
    addEventListener('resize', close)
  }
  list.onmousedown = e => e.preventDefault() // the field keeps the focus
  el.addEventListener('click', () => (isOpen() ? close() : open(true)))
  el.addEventListener('input', () => open(!el.value.trim()))
  el.addEventListener('blur', close)
  el.addEventListener('keydown', e => {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      const down = e.key === 'ArrowDown'
      if (!isOpen()) open(true)
      mark(at < 0 ? (down ? 0 : shown.length - 1) : (at + (down ? 1 : -1) + shown.length) % shown.length)
      $$('button', list)[at]?.scrollIntoView({ block: 'nearest' })
    } else if (e.key === 'Enter' && isOpen() && at >= 0) {
      e.preventDefault()
      choose(shown[at]!)
    } else if (e.key === 'Escape' && isOpen()) {
      // Only the list closes, not the dialog it's in.
      e.preventDefault()
      e.stopPropagation()
      close()
    }
  })
}
