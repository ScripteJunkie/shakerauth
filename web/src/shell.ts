import { attempt, Failure, said } from './api'
import { counts, directory } from './data'
import { launcher } from './launcher'
import { signOutHere } from './leave'
import { draw, show } from './router'
import { openPalette } from './search'
import { user } from './state'
import type { Can } from './types'
import { $, $$, avatar, html, ic, maybe, put, raw, known, refocus } from './ui'

document.addEventListener('click', e => {
  const a = (e.target as Element).closest<HTMLAnchorElement>('a[data-nav]')
  if (a && !e.metaKey && !e.ctrlKey && !e.shiftKey) {
    e.preventDefault()
    void show(a.pathname)
  }
})

type Icon = Parameters<typeof ic>[0]
/** Everyone's own pages, then the admin ones, in sidebar order. */
export const own: [string, Icon, string][] = [
  ['/account', 'user', 'Profile'],
  ['/account/preferences', 'sliders', 'Preferences'],
  ['/account/appearance', 'palette', 'Appearance'],
  ['/account/security', 'lock', 'Security'],
  ['/account/devices', 'device', 'Devices'],
]
export const sections: [string, Icon, string, keyof Can][] = [
  ['/admin/apps', 'grid', 'Apps', 'apps'],
  ['/admin/people', 'users', 'People', 'people'],
  ['/admin/groups', 'layers', 'Groups', 'people'],
  ['/admin/activity', 'log', 'Activity', 'settings'],
  ['/admin/settings', 'gear', 'Settings', 'settings'],
]
export const allowed = () => sections.filter(s => user().can[s[3]])

let visit = 0
let drawn = ''
let edited = false // something typed in a form on this page isn't saved yet

/** Takes the window away. Whoever calls this draws what's underneath. */
export function closeWindow() {
  if ($('#over').hidden) return
  $('#over').hidden = true
  put($('#over'), '')
  $('#root').inert = false
  drawn = ''
}
// A click outside or Escape closes the window, unless that would lose something typed.
const leave = () => {
  if (!edited) void show('/').then(() => maybe('.avbtn')?.focus({ preventScroll: true }))
}
$('#over').onclick = e => {
  if (e.target === e.currentTarget) leave()
}
$('#over').addEventListener('input', e => {
  if ((e.target as Element).closest('form')) edited = true
})
addEventListener('keydown', e => {
  if (e.key !== 'Escape' || $('#over').hidden || maybe('dialog[open], [popover]:popover-open:not(#toast)')) return
  if (e.target instanceof HTMLInputElement && e.target.type === 'search' && e.target.value) return // Escape clears it
  leave()
})

/** Draws a page in the window, over the launcher. The old page stays until the new one is ready, so nothing flashes. */
export async function shell(page: (view: HTMLElement) => Promise<void>) {
  const mine = ++visit,
    path = location.pathname,
    here = (p: string) => path === p || (p !== '/account' && path.startsWith(p + '/'))
  const nav = (p: string, i: Icon, t: string) =>
    html`<a class="nav" href="${p}" data-nav ${here(p) && raw('aria-current="page"')}>${ic(i)}<span>${t}</span><small class="num" data-count="${p.split('/')[2]}"></small></a>`
  const me = user(),
    admin = allowed()
  if (!maybe('#home')) launcher()
  if ($('#over').hidden) {
    put(
      $('#over'),
      html`<div id="win" role="dialog" aria-modal="true" aria-label="Settings"><nav id="side" popover aria-label="Main"></nav>
      <div id="bar"><button class="iconbtn" id="burger" popovertarget="side" aria-label="Show navigation">${ic('panel')}</button><nav id="crumbs" aria-label="Breadcrumb"></nav><a class="btn sq" id="close" href="/" data-nav aria-label="Close">${ic('x')}</a></div>
      <main id="view" tabindex="-1"></main></div>`,
    )
    $('#over').hidden = false
    $('#root').inert = true
  }
  put(
    $('#side'),
    html`<button class="search" id="so">${ic('search')}Search<kbd>${shortcut}</kbd></button>
    <div class="navs"><h2 class="grp">Account</h2>${own.map(([p, i, t]) => nav(p, i, t))}${admin.length > 0 && html`<h2 class="grp">Admin</h2>${admin.map(([p, i, t]) => nav(p, i, t))}`}</div>
    <div class="me">${avatar(me.username)}<span class="two"><b>${known(me)}</b><small class="mut">${me.username}</small></span><button class="iconbtn" id="out" aria-label="Sign out" title="Sign out">${ic('out')}</button></div>`,
  )
  $('#so').onclick = openPalette
  $('#out').onclick = signOut
  const count = () => $$('[data-count]').forEach(x => (x.textContent = String(counts[x.dataset.count!] ?? '')))
  count()
  if (admin.length && !Object.keys(counts).length)
    directory().then(count, () => {
      /* they're only a hint */
    })

  const old = $('#view'),
    view = document.createElement('main'),
    same = drawn === path,
    focused = document.activeElement?.id
  view.id = 'view'
  view.tabIndex = -1
  const slow = setTimeout(() => {
    if (mine === visit) put(old, html`<p class="loading" role="status">Loading</p>`)
  }, 400)
  try {
    await page(view)
  } catch (e) {
    const gone = e instanceof Failure && e.status === 404
    put(
      view,
      html`<div class="empty"><h1>${gone ? 'Not found' : "Couldn't load this page"}</h1><p class="mut">${said(e)}</p>${!gone && html`<button class="btn" id="retry">Try again</button>`}</div>`,
    )
    const b = maybe('#retry', view)
    if (b) b.onclick = () => draw()
  } finally {
    clearTimeout(slow)
  }
  if (mine !== visit || !old.isConnected) return // they've moved on
  const { scrollTop } = old
  old.replaceWith(view)
  count()
  crumbs(path, view)
  edited = false
  drawn = path
  if (same) {
    view.scrollTop = scrollTop
    if (focused) refocus(maybe(`#${CSS.escape(focused)}`, view))
  } else view.focus({ preventScroll: true })
}
/** Where this page is. The parts above it are links. */
function crumbs(path: string, view: HTMLElement) {
  const mine = own.find(x => x[0] === path),
    at = mine ?? sections.find(x => path.startsWith(x[0]))
  if (!at) return
  const inside = path.split('/').length > 3 && !mine
  put(
    $('#crumbs'),
    html`${ic(at[1])}<span class="up">${mine ? 'Account' : 'Admin'}</span>${inside ? html`<a href="${at[0]}" data-nav>${at[2]}</a><b>${maybe('h1', view)?.textContent}</b>` : html`<b>${at[2]}</b>`}`,
  )
}
export const shortcut = /Mac|iP/.test(navigator.platform) ? '⌘K' : 'Ctrl K'
export const signOut = (e: MouseEvent) =>
  attempt(e.currentTarget as HTMLButtonElement, async () => {
    await signOutHere()
  })
