import { held } from './pin'
import { $, $$, html, ic, maybe, put, twice } from './ui'

export interface Choice {
  icon: Parameters<typeof ic>[0]
  text: string
  run?: () => unknown
  /** What to ask before doing something that can't be undone. */
  sure?: string
  /** What's in its submenu, in groups. */
  more?: Choice[][]
}

// The browser's own way of closing a popover would close this one as soon as the right button is let go.
const menu = $('#ctx'),
  side = $('#sub')
let back: HTMLElement | null = null,
  opener: HTMLElement | null = null,
  soon: ReturnType<typeof setTimeout> | undefined
const isOpen = (el = menu) => el.matches(':popover-open')
const within = (t: EventTarget | null) => menu.contains(t as Node) || side.contains(t as Node)

function closeSide() {
  clearTimeout(soon)
  opener?.setAttribute('aria-expanded', 'false')
  if (side.contains(document.activeElement)) opener?.focus({ preventScroll: true })
  opener = null
  if (isOpen(side)) side.hidePopover()
}
export function closeMenu() {
  if (!isOpen()) return
  const had = within(document.activeElement) || document.activeElement === document.body
  closeSide()
  menu.hidePopover()
  if (had) back?.focus({ preventScroll: true })
}
addEventListener('pointerdown', e => within(e.target) || closeMenu(), true)
addEventListener('scroll', e => within(e.target) || held(e) || closeMenu(), { capture: true, passive: true })
addEventListener('resize', closeMenu)
addEventListener('blur', closeMenu)
addEventListener(
  'keydown',
  e => {
    if (!isOpen() || (e.key !== 'Escape' && e.key !== 'Tab')) return
    e.preventDefault()
    e.stopPropagation()
    if (opener && e.key === 'Escape') closeSide()
    else closeMenu()
  },
  true,
)
menu.oncontextmenu = side.oncontextmenu = e => e.preventDefault()

/** Fills a menu. `up` goes back to the menu before, when there's no room for both. */
function fill(el: HTMLElement, groups: Choice[][], up?: { text: string; go: () => void }) {
  const all = groups.flat()
  let n = 0
  put(
    el,
    html`${up && html`<div class="mis"><button class="nav" data-up>${ic('left')}<span>${up.text}</span></button></div>`}${groups
      .filter(g => g.length)
      .map(
        g =>
          html`<div class="mis">${g.map(c => html`<button class="nav" data-n="${n++}" ${c.more && html`aria-haspopup="menu" aria-expanded="false"`}>${ic(c.icon)}<span>${c.text}</span>${c.more && ic('right')}</button>`)}</div>`,
      )}`,
  )
  const top = maybe('[data-up]', el)
  if (top) top.onclick = () => up!.go()
  $$<HTMLButtonElement>('[data-n]', el).forEach((b, i) => {
    const c = all[i]!,
      go = () => {
        closeSide()
        menu.hidePopover()
        c.run?.()
      }
    if (el === menu)
      b.onpointerenter = e => {
        if (e.pointerType !== 'mouse') return
        clearTimeout(soon)
        // Time to cross the other choices on the way to the submenu.
        if (opener !== b) soon = setTimeout(() => (c.more && fits() ? openSide(b, c.more) : closeSide()), opener ? 260 : 120)
      }
    if (c.more) {
      b.onclick = e => {
        const typed = !e.detail // by keyboard, so the focus shows
        if (fits()) return openSide(b, c.more!)
        const { left, top } = menu.getBoundingClientRect(),
          at = (el: HTMLElement) => {
            place(menu, left, top)
            ;(typed ? el : menu).focus({ preventScroll: true })
          }
        closeSide()
        fill(menu, c.more!, {
          text: c.text,
          go: () => {
            fill(menu, groups, up)
            at($$('[data-n]', menu)[i]!)
          },
        })
        at($('[data-up]', menu))
      }
      return
    }
    if (!c.sure) return (b.onclick = go)
    const label = $('span', b)
    twice(label, c.sure, go)
    b.onclick = e => e.target !== label && label.click()
  })
  el.tabIndex = -1
  el.onkeydown = k => {
    const items = $$<HTMLButtonElement>('button', el),
      now = document.activeElement as HTMLButtonElement,
      at = items.indexOf(now)
    if (k.key === 'ArrowRight' && now.matches('[aria-haspopup]')) {
      now.click()
      if (opener) $('button', side).focus()
    } else if (k.key === 'ArrowLeft' && el === side) closeSide()
    else if (k.key === 'ArrowLeft' && up) up.go()
    else {
      const by = { ArrowDown: 1, ArrowUp: -1 }[k.key]
      if (!by) return
      items[at < 0 ? (by > 0 ? 0 : items.length - 1) : (at + by + items.length) % items.length]?.focus()
    }
    k.preventDefault()
  }
}
/** Whether a submenu can be beside the menu. */
const fits = () => {
  const r = menu.getBoundingClientRect(),
    need = menu.offsetWidth + 4
  return document.documentElement.clientWidth - r.right > need || r.left > need
}
function openSide(b: HTMLElement, groups: Choice[][]) {
  if (opener === b) return
  closeSide()
  opener = b
  b.setAttribute('aria-expanded', 'true')
  fill(side, groups)
  side.showPopover()
  const r = menu.getBoundingClientRect(),
    right = document.documentElement.clientWidth - r.right > side.offsetWidth + 4
  place(side, right ? r.right - 2 : r.left - side.offsetWidth + 2, b.getBoundingClientRect().top - 7)
  side.style.transformOrigin = right ? '0 20px' : '100% 20px'
  side.onpointerenter = () => clearTimeout(soon)
}
/** Inside the screen, wherever it was asked for. */
function place(el: HTMLElement, left: number, top: number) {
  const x = Math.max(8, Math.min(left, document.documentElement.clientWidth - el.offsetWidth - 8)),
    y = Math.max(8, Math.min(top, innerHeight - el.offsetHeight - 8))
  el.style.left = x + 'px'
  el.style.top = y + 'px'
  return [x, y] as const
}

/** The menu for whatever was right-clicked, in groups. */
export function openMenu(e: MouseEvent, groups: Choice[][]) {
  e.preventDefault()
  closeSide()
  if (!within(document.activeElement)) back = document.activeElement as HTMLElement | null
  fill(menu, groups)
  if (isOpen()) menu.hidePopover()
  menu.showPopover()
  const [x, y] = place(menu, e.clientX, e.clientY)
  menu.style.transformOrigin = `${e.clientX - x}px ${e.clientY - y}px`
  menu.focus({ preventScroll: true })
}
