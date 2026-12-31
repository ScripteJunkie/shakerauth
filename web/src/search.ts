import { directory, plural, type Directory } from './data'
import { face } from './icons'
import { launch } from './launcher'
import { tile } from './parts'
import { closeAll, show } from './router'
import { allowed, own } from './shell'
import { state, user } from './state'
import type { App } from './types'
import { $, $$, Html, avatar, host, html, ic, maybe, put, known } from './ui'

interface Hit {
  t: string
  /** Shown after the name, and searched too. */
  k: string
  /** The heading it goes under. */
  g: string
  i: Html
  go: () => unknown
  /** Also found by this, without showing it. */
  also?: string
  /** Picking it doesn't close the search. */
  stay?: boolean
}
let hits: Hit[] = [],
  chosen = 0,
  category = '',
  found: Directory | null = null

export function openPalette() {
  const { me } = state
  if (!me?.enrolled || me.needsCode || maybe('dialog[open]:not(#folder)')) return
  closeAll()
  const d = $<HTMLDialogElement>('#palette')
  put(
    d,
    html`<div class="pqbar">${ic('search')}<span id="pcat"></span><input id="pq" placeholder="Search" aria-label="Search" autocomplete="off" role="combobox" aria-expanded="true" aria-controls="res"><button class="key" id="pqx" aria-label="Close">Esc</button></div><div id="res" role="listbox" aria-label="Results"></div>`,
  )
  found = null
  d.showModal()
  only('')
  // Managers can jump to any app, person or group they look after.
  if (allowed().length)
    directory().then(
      x => {
        found = x
        if (d.open) results()
      },
      () => {
        /* the apps and pages still work */
      },
    )
  $('#pqx').onclick = () => d.close()
  $('#pq').oninput = () => {
    chosen = 0
    results()
    $('#res').scrollTop = 0
  }
  $('#pq').onkeydown = e => {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      mark((chosen + (e.key === 'ArrowDown' ? 1 : -1) + hits.length) % (hits.length || 1))
      maybe('#res .on')?.scrollIntoView({ block: 'nearest' })
    }
    if (e.key === 'Enter') {
      e.preventDefault()
      pick(chosen)
    }
    if (e.key === 'Backspace' && category && !(e.target as HTMLInputElement).value) only('')
  }
}
/** Shows only one category's apps, or everything again. */
function only(c: string) {
  category = c
  chosen = 0
  const q = $<HTMLInputElement>('#pq')
  q.value = ''
  q.placeholder = c ? 'Search in ' + c : 'Search'
  put($('#pcat'), c ? html`<button class="chip" aria-label="Remove ${c} filter">${c}${ic('x')}</button>` : '')
  const chip = maybe('.chip')
  if (chip)
    chip.onclick = () => {
      only('')
      q.focus()
    }
  results()
  $('#res').scrollTop = 0
}
const counted = (l: App[]) => {
  const links = l.filter(a => a.own).length
  return [l.length > links && plural(l.length - links, 'app'), links && plural(links, 'link')].filter(Boolean).join(', ')
}
function results() {
  const q = $<HTMLInputElement>('#pq').value.trim().toLowerCase(),
    { can } = user()
  const cats = [...new Set(state.apps.map(a => a.category).filter(Boolean))].sort((a, b) => a.localeCompare(b))
  const all: Hit[] = [
    // Apps come before links, however they're arranged.
    ...[...state.apps]
      .sort((a, b) => Number(!!a.own) - Number(!!b.own))
      .filter(a => !category || a.category === category)
      .map(a => ({
        t: a.name,
        k: host(a.url),
        also: a.category,
        g: a.own ? 'Links' : 'Apps',
        i: face(a, true),
        go: () => launch(a, maybe(`[data-app="${a.id}"] .face`)),
      })),
    ...(category ? [] : cats).map(c => ({
      t: c,
      k: counted(state.apps.filter(a => a.category === c)),
      g: 'Categories',
      i: ic('tag'),
      stay: true,
      go: () => only(c),
    })),
    ...(category ? [] : own).map(([p, i, t]) => ({ t, k: '', g: 'Account', i: ic(i), go: () => show(p) })),
    ...(category ? [] : allowed()).map(([p, i, t]) => ({ t, k: '', g: 'Admin', i: ic(i), go: () => show(p) })),
  ]
  if (q && found && !category) {
    if (can.people) {
      all.push(...found.people.map(p => ({ t: known(p), k: p.username, g: 'People', i: avatar(p.username), go: () => show('/admin/people/' + p.id) })))
      all.push(...found.groups.map(g => ({ t: g.name, k: '', g: 'Groups', i: tile(g), go: () => show('/admin/groups/' + g.id) })))
    }
    if (can.apps) all.push(...found.apps.map(a => ({ t: a.name, k: '', g: 'Manage apps', i: face(a, true), go: () => show('/admin/apps/' + a.id) })))
  }
  // Names that start with what's typed, then names that contain it, then addresses and headings.
  const rank = (x: Hit) => {
    const t = x.t.toLowerCase()
    return t.split(/\s+/).some(w => w.startsWith(q))
      ? 0
      : t.includes(q)
        ? 1
        : q.length > 1 &&
            ` ${x.stay ? '' : x.k} ${x.g} ${x.also ?? ''}`
              .toLowerCase()
              .split(/(?=[^a-z0-9])/)
              .some(w => w.slice(1).startsWith(q))
          ? 2
          : 3
  }
  // The heading with the best match goes first, with its five best.
  const under = Map.groupBy(
    all.filter(x => rank(x) < 3).sort((a, b) => rank(a) - rank(b)),
    x => x.g,
  )
  const shown = [...under].map(([g, l]) => [g, category ? l : l.slice(0, 5)] as const)
  hits = shown.flatMap(x => x[1])
  chosen = Math.min(chosen, Math.max(0, hits.length - 1))
  let n = 0
  put(
    $('#res'),
    hits.length
      ? shown.map(
          ([g, l]) =>
            html`<div role="group" aria-label="${g}"><h3>${g}</h3>${l.map(x => html`<button role="option" tabindex="-1" id="hit${n}" data-hit="${n++}">${x.i}<span>${x.t}</span><small class="mut">${x.k}</small><span class="key">${ic('enter')}</span></button>`)}</div>`,
        )
      : html`<p class="none mut">No results</p>`,
  )
  $$('[data-hit]').forEach(b => {
    b.onmousedown = e => e.preventDefault() // typing goes on
    b.onclick = () => pick(Number(b.dataset.hit))
    b.onmousemove = () => mark(Number(b.dataset.hit))
  })
  mark(chosen)
}
function mark(i: number) {
  chosen = i
  $$('[data-hit]').forEach(b => {
    const on = Number(b.dataset.hit) === i
    b.classList.toggle('on', on)
    b.setAttribute('aria-selected', String(on))
  })
  $('#pq').setAttribute('aria-activedescendant', hits.length ? 'hit' + i : '')
}
const pick = (i: number) => {
  const x = hits[i]
  if (x?.stay) x.go()
  else if (x) {
    $<HTMLDialogElement>('#palette').close()
    x.go()
  }
}
addEventListener('keydown', e => {
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k' && state.me?.enrolled) {
    e.preventDefault()
    openPalette()
  }
})
