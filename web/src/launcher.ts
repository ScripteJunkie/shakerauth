import { type Choice, openMenu } from './contextmenu'
import { type Board, movable, setSpots, slide, sortable, stopDrag } from './drag'
import { plural } from './data'
import { toTop } from './gate'
import { grow, liftTile, pop } from './folder'
import { arrange, type Arrangement, beside, forgetPlaces, pack, reading, remember, type Spot } from './grid'
import { face, kind, mark } from './icons'
import { appsIn, filled, join, saveSlots, slots } from './layout'
import { editClock, homeClock } from './homeclock'
import { look, phone, view } from './look'
import { menuButton, wireMenu } from './menu'
import { attempt } from './api'
import { editLink, removeLink } from './ownlinks'
import { openPalette } from './search'
import { show } from './router'
import { shortcut } from './shell'
import { state, user } from './state'
import type { App, Slot } from './types'
import { $, host, html, ic, maybe, put, toast } from './ui'
import { opensWidget, openWidget } from './expand'
import { editWidget, refresh, removeWidget, tapWidget, widgetChoices, widgetTile } from './widgets'

/** One slot on the launcher, as a card or an icon. */
export const slotTile = (s: Slot, cards: boolean) => {
  if (s.widget) return widgetTile(s.widget)
  const [a, ...more] = appsIn(s)
  if (!a) return html``
  if (!s.folder) return appTile(a, cards)
  return html`<button class="tile ${cards && 'glass'}" data-folder><span class="face fold">${[a, ...more].slice(0, 4).map(x => face(x))}</span><span class="lbl">${s.folder}<small>${plural(more.length + 1, 'app')}</small></span></button>`
}
const appTile = (a: App, cards: boolean) =>
  html`<a class="tile ${cards && 'glass'}" href="${a.url}" data-app="${a.id}" title="${look.hideNames && !cards && a.name}">${face(a)}<span class="lbl">${a.name}<small>${host(a.url)}</small></span></a>`

export function launcher() {
  stopDrag()
  const me = user()
  const cards = view() === 'cards',
    list = slots(),
    fresh = !maybe('#home')
  put(
    $('#root'),
    html`<div id="home"><header class="hbar">${menuButton()}</header>
    <main class="mid"><h1 class="unseen">Your apps</h1><div id="when">${homeClock()}</div>
    ${state.apps.length > 0 && !look.hideSearch && html`<button class="hsearch glass" id="search">${ic('search')}Search<kbd>${shortcut}</kbd></button>`}
    ${
      !state.apps.length &&
      html`<div class="nothing glass"><h2>No apps yet</h2><p class="mut">${me.can.apps ? 'Add an app, or assign one to yourself.' : 'No apps have been assigned to you.'}</p><div class="acts"><button class="btn" id="addlink">Add link</button>${me.can.apps && html`<a class="btn pri" href="/admin/apps" data-nav id="first">Manage apps</a>`}</div></div>`
    }${list.length > 0 && html`<div class="launch ${!cards && 'icons'}">${list.map(s => slotTile(s, cards))}</div>`}</main></div>`,
  )
  wireMenu()
  if (fresh) toTop()
  if (state.arriving) {
    state.arriving = false
    const w = $('#wall')
    w.classList.remove('arrive')
    void w.offsetWidth
    w.classList.add('arrive')
  }
  {
    const b = maybe('#search')
    if (b) b.onclick = openPalette
  }
  {
    const b = maybe('#menusearch')
    if (b) b.onclick = openPalette
  }
  {
    const b = maybe('#addlink')
    if (b) b.onclick = () => editLink(null, launcher)
  }
  refresh()
  $('#home').oncontextmenu = e => menuFor(e, list)
  held($('#home'))
  showClock()
  const grid = maybe('#home .launch')
  if (!grid) return
  opens(grid, list)
  arrangeHome(grid, list)
  const b = home(grid, list)
  sortable(b)
  movable(b)
  // One that was just added may have found its place further down.
  const widgets = list.filter(s => s.widget)
  if (shown >= 0 && widgets.length > shown) grid.children[list.indexOf(widgets[0]!)]?.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
  shown = widgets.length
}

/** Draws only the clock again, so nothing else moves while it's being edited. */
export function showClock() {
  const box = maybe('#when')
  if (!box) return
  put(box, homeClock())
  const b = maybe('button', box)
  if (b) b.onclick = () => editClock(showClock)
}

/** Holding a finger on an empty part is a right click there. Tiles do this themselves. */
function held(el: HTMLElement) {
  let timer: number | undefined
  const stop = () => clearTimeout(timer)
  el.onpointerdown = e => {
    stop()
    if (e.pointerType === 'mouse' || (e.target as Element).closest('.tile, .hbar, button, a')) return
    const { clientX, clientY, target } = e
    timer = window.setTimeout(() => target?.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX, clientY })), 500)
  }
  el.onpointermove = e => (Math.abs(e.movementX) > 3 || Math.abs(e.movementY) > 3) && stop()
  el.onpointerup = el.onpointercancel = stop
  el.addEventListener('contextmenu', stop) // Android sends its own
}

/** Clicking a tile opens its app or folder. */
function opens(grid: HTMLElement, list: Slot[]) {
  // A widget is no link or button itself, so it's given their keys.
  grid.onkeydown = e => {
    const t = e.target as HTMLElement
    if ((e.key !== 'Enter' && e.key !== ' ') || e.shiftKey || !t.matches('.tile.widget')) return
    e.preventDefault()
    t.click()
  }
  grid.onclick = e => {
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
    const t = (e.target as Element).closest<HTMLElement>('.tile')
    if (!t) return
    e.preventDefault()
    const a = state.apps.find(a => a.id === Number(t.dataset.app))
    if (a) {
      launch(a, $('.face', t))
      $<HTMLDialogElement>('#folder').close()
    } else {
      const s = list[[...grid.children].indexOf(t)]
      const app = s?.widget?.kind === 'app' && state.apps.find(a => a.id === s.widget!.app)
      if (app) launch(app, $('.wbox', t))
      else if (s?.widget && tapWidget(s.widget, e.target as Element)) return
      else if (s?.widget) expand(list, s)
      else if (s?.folder) openFolder(list, s)
    }
  }
}

const expand = (list: Slot[], s: Slot) => {
  const w = s.widget!,
    a = state.apps.find(a => a.id === w.app)
  openWidget(w, () => editWidget(list, s, launcher), a && (() => launch(a)))
}

/** Puts the tiles and what they stand for in a new order, without drawing them again. */
function rearrange<T>(grid: HTMLElement, list: T[], order: number[]) {
  const tiles = [...grid.children]
  grid.append(...order.map(i => tiles[i]!))
  list.splice(0, list.length, ...order.map(i => list[i]!))
}

/** How the launcher is laid out now. */
let now: Arrangement | null = null,
  shown = -1 // how many widgets there were
/** How many tiles fit side by side. */
function fits() {
  const wide = $('.mid').clientWidth - 48
  if (view() === 'cards') return Math.max(2, Math.min(4, Math.floor((wide + 12) / 252)))
  return phone.matches ? 4 : Math.max(4, Math.min(12, Math.floor((Math.min(1000, wide) + 52) / (look.size + 52))))
}
/** Puts every tile in its place, and lines the search box up with the columns. */
function arrangeHome(grid: HTMLElement, list: Slot[]) {
  const a = (now = arrange(list, view(), fits())),
    { fit } = a.grid
  grid.classList.add('placed')
  grid.style.setProperty('--fit', String(fit))
  setSpots(grid, [...grid.children] as HTMLElement[], a.spots, a.cols)
  // As many columns as look right for a search box, in the middle.
  let across = a.cols
  const wide = (n: number) => (view() === 'icons' ? n * (look.size + 52) - 52 : 0)
  if (view() === 'icons') while (across > 2 && wide(across) > 620) across -= 2
  const box = maybe('#search')
  if (box && !phone.matches)
    box.style.width =
      view() === 'icons' ? `min(100%, ${Math.max(344, wide(across))}px)` : fit === 4 ? 'calc((min(1080px, 100%) - 12px) / 2)' : 'min(1080px, 100%)'
}
let resized: number | undefined
addEventListener('resize', () => {
  cancelAnimationFrame(resized!)
  resized = requestAnimationFrame(() => {
    if (now && maybe('#home .launch') && (fits() !== now.fits || view() !== now.grid.view)) launcher()
  })
})

/** Packs everything, and offers to put it back. */
function tidy(list: Slot[]) {
  const grid = maybe('#home .launch')
  if (!now || !grid) return
  const tiles = [...grid.children] as HTMLElement[],
    was = list.map(s => ({ ...s, apps: [...s.apps] })),
    slots = [...list],
    { grid: g, key, fits, spots } = now
  slide(grid, tiles, () => {
    const order = reading(spots),
      next: Spot[] = []
    pack(
      g,
      order.map(i => list[i]!),
    ).forEach((s, n) => (next[order[n]!] = s))
    forgetPlaces(list, g.view, fits)
    // Fewer than fill a row are centered instead.
    if (phone.matches || Math.max(...next.map(s => s.x + s.w)) === g.cols) remember(list, key, next)
    if (!phone.matches) rearrange(grid, list, reading(next))
    arrangeHome(grid, list)
  })
  saveSlots(list)
  toast('Layout tidied', () => {
    if (grid.isConnected) {
      slide(grid, tiles, () => {
        grid.append(...tiles)
        list.splice(0, list.length, ...slots)
        list.forEach((s, i) => (s.at = was[i]!.at))
        arrangeHome(grid, list)
      })
      saveSlots(list)
    } else if (user().layout.length === was.length) {
      saveSlots(was)
      if (maybe('#home')) launcher()
    }
  })
}

const home = (grid: HTMLElement, list: Slot[]): Board => ({
  grid,
  free: () => ({
    grid: now!.grid,
    spots: now!.spots,
    land(spots) {
      remember(list, now!.key, spots)
      // Other screens follow the order until they're arranged themselves. A phone doesn't decide it for them.
      if (!phone.matches) rearrange(grid, list, reading(spots))
      saveSlots(list)
      slide(grid, [...grid.children] as HTMLElement[], () => arrangeHome(grid, list))
    },
  }),
  joins: (from, into) => !list[from]!.folder && !list[from]!.widget && !list[into]!.widget,
  join(from, into, order) {
    const target = list[into]!,
      made = !target.folder
    join(target, list[from]!)
    list = order.map(i => list[i]!).filter(filled)
    saveSlots(list)
    launcher()
    const t = $('#home .launch').children[list.indexOf(target)]
    pop(t)
    if (made) setTimeout(() => openFolder(list, target, true), 260)
  },
  drop: () => {}, // land() instead
  cancel: launcher,
})

function ungroup(list: Slot[], s: Slot) {
  list.splice(list.indexOf(s), 1, ...s.apps.map(id => ({ folder: '', apps: [id] })))
  saveSlots(list)
  launcher()
}

/** The right-click menu: for the tile under the pointer, then for the launcher itself. */
function menuFor(e: MouseEvent, list: Slot[]) {
  const t = (e.target as Element).closest<HTMLElement>('.tile'),
    a = state.apps.find(a => a.id === Number(t?.dataset.app)),
    s = a ? list.find(s => s.apps.includes(a.id)) : t && list[[...t.parentElement!.children].indexOf(t)],
    save = () => {
      $<HTMLDialogElement>('#folder').close()
      saveSlots(list)
      launcher()
    }
  const afresh = () => {
    $<HTMLDialogElement>('#folder').close()
    launcher()
  }
  const mine: Choice[] = [],
    move: Choice[] = []
  if (a && s) {
    mine.push(
      look.newTab
        ? { icon: 'open', text: 'Open in this tab', run: () => launch(a, t && $('.face', t), false) }
        : { icon: 'open', text: 'Open in new tab', run: () => launch(a, null, true) },
    )
    if (a.own)
      mine.push(
        { icon: 'pencil', text: 'Edit link', run: () => editLink(a, launcher) },
        { icon: 'x', text: 'Delete link', run: () => attempt(null, () => removeLink(a, afresh)) },
      )
    else if (user().can.apps) mine.push({ icon: 'pencil', text: 'Edit app', run: () => show('/admin/apps/' + a.id) })
    const alone = (): Slot => {
      s.apps = s.apps.filter(id => id !== a.id)
      return { folder: '', apps: [a.id] }
    }
    if (s.folder)
      move.push({
        icon: 'minus',
        text: 'Remove from folder',
        run: () => {
          list.splice(list.indexOf(s) + 1, 0, alone())
          save()
        },
      })
    else {
      const folders = list
          .filter(f => f.folder)
          .map((f): Choice => ({
            icon: 'folder',
            text: f.folder,
            run: () => {
              join(f, s)
              save()
            },
          })),
        fresh: Choice = {
          icon: 'plus',
          text: 'New folder',
          run: () => {
            s.folder = 'New folder'
            save()
            openFolder(list, s, true)
          },
        }
      move.push(folders.length ? { icon: 'folder', text: 'Move to folder', more: [folders, [fresh]] } : fresh)
    }
  } else if (s?.folder)
    mine.push(
      { icon: 'folder', text: 'Open', run: () => openFolder(list, s) },
      { icon: 'pencil', text: 'Rename', run: () => openFolder(list, s, true) },
      { icon: 'ungroup', text: 'Ungroup', run: () => ungroup(list, s) },
    )
  else if (s?.widget)
    mine.push(
      // A click opens the app itself, so this is the only way to the rest of its values.
      ...(s.widget.kind === 'app' && opensWidget(s.widget) ? [{ icon: 'expand' as const, text: 'Details', run: () => expand(list, s) }] : []),
      ...widgetChoices(s.widget),
      { icon: 'pencil', text: 'Edit widget', run: () => editWidget(list, s, launcher) },
      { icon: 'x', text: 'Remove widget', run: () => removeWidget(list, s, launcher) },
    )
  const inFolder = $<HTMLDialogElement>('#folder').open
  openMenu(e, [
    mine,
    move,
    inFolder
      ? []
      : [
          { icon: 'link', text: 'Add link', run: () => editLink(null, launcher) },
          { icon: 'plus', text: 'Add widget', run: () => editWidget(list, null, launcher) },
          ...(list.length > 1 ? [{ icon: 'grid', text: 'Tidy up', run: () => tidy(list) } as const] : []),
        ],
  ])
}

function openFolder(list: Slot[], s: Slot, fresh = false) {
  const d = $<HTMLDialogElement>('#folder')
  put(
    d,
    html`<div class="fbg"></div><div class="fh"><input id="fname" value="${s.folder}" maxlength="40" aria-label="Folder name" autocomplete="off" spellcheck="false"></div>
    <div class="launch icons" tabindex="-1" autofocus>${appsIn(s).map(a => appTile(a, false))}</div>`,
  )
  const grid = $('.launch', d),
    name = $<HTMLInputElement>('#fname', d)
  // Closing the folder keeps a name that was still being typed.
  name.onchange = d.onclose = () => {
    name.value = name.value.trim() || s.folder
    if (name.value === s.folder) return
    s.folder = name.value
    saveSlots(list)
    launcher()
  }
  name.onkeydown = e => {
    if (e.key === 'Enter') name.blur()
  }
  opens(grid, list)
  grid.oncontextmenu = e => menuFor(e, list)
  const b: Board = {
    grid,
    drop(order) {
      rearrange(grid, s.apps, order)
      saveSlots(list)
      launcher()
      liftTile($('#home .launch').children[list.indexOf(s)])
    },
    cancel: () => {},
    out: {
      panel: d,
      // The app leaves the folder and lands on the launcher, still held.
      leave(from) {
        const [id] = s.apps.splice(from, 1)
        const app: Slot = { folder: '', apps: [id!] }
        d.close()
        const under = $('#home .launch'),
          after = under.children[list.indexOf(s)]!,
          t = document.createElement('template')
        put(t, slotTile(app, view() === 'cards'))
        after.after(t.content)
        const next = [...list]
        next.splice(list.indexOf(s) + 1, 0, app)
        const to = home(under, next),
          spots = [...now!.spots]
        // Next to its folder until it's carried somewhere else.
        spots.splice(next.indexOf(app), 0, beside(now!.grid, spots, list.indexOf(s)))
        now = { ...now!, spots }
        return {
          from: next.indexOf(app),
          board: {
            ...to,
            free() {
              const f = to.free!()
              return {
                ...f,
                land(spots) {
                  f.land(spots)
                  launcher() // the folder has one app less
                },
              }
            },
            cancel() {
              s.apps.splice(from, 0, id!)
              launcher()
            },
          },
        }
      },
    },
  }
  sortable(b)
  movable(b)
  if (!d.open) {
    liftTile($('#home .launch').children[list.indexOf(s)])
    d.showModal()
    grow()
  }
  if (fresh) name.select()
}

// In this tab, the icon grows to fill the screen while the browser fetches the app behind it.
export function launch(a: App, from?: HTMLElement | null, newTab = look.newTab) {
  if (newTab) {
    open(a.url, '_blank', 'noopener')
    return
  }
  if (from && !matchMedia('(prefers-reduced-motion:reduce)').matches && !maybe('#fly')) {
    const r = from.getBoundingClientRect(),
      f = document.createElement('div'),
      own = kind(a) === 'glyph'
    f.id = 'fly'
    if (own) {
      f.className = 'own'
      f.style.background = a.color
    }
    put(f, html`${mark(a)}<p role="status">Opening ${a.name}</p>`)
    document.body.append(f)
    const at = (t: number, l: number, w: number, h: number, b: string) => ({
      top: t + 'px',
      left: l + 'px',
      width: w + 'px',
      height: h + 'px',
      borderRadius: b,
    })
    f.animate([at(r.top, r.left, r.width, r.height, '14px'), at(0, 0, innerWidth, innerHeight, '0px')], {
      duration: 260,
      easing: 'cubic-bezier(.2,.8,.2,1)',
      fill: 'forwards',
    })
    setTimeout(() => f.remove(), 8000) // the app never answered, so give the launcher back
  }
  location.href = a.url
}
// Safari on a phone only shows a tile as pressed if something listens for touches.
addEventListener('touchstart', () => {}, { passive: true })
addEventListener('pageshow', () => maybe('#fly')?.remove())
