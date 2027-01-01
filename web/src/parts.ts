import { dialog, foot } from './dialog'
import { onSubmit } from './gate'
import { face } from './icons'
import { show } from './router'
import type { Badge, Group, Person } from './types'
import { $, $$, Html, avatar, err, html, ic, input, maybe, put, raw, known } from './ui'

/** A group's tile: the same colors every time, from its key. */
export const tile = (g: Group) => html`<span class="gtile">${avatar(g.key)}${ic('layers')}</span>`

/** An icon with a name, and optionally a second line. */
export const named = (icon: Html, name: string, sub: Html | string | false = false) =>
  html`<span class="cell">${icon}<span class="two"><b>${name}</b>${sub && html`<small class="mut">${sub}</small>`}</span></span>`

/** A dropdown. Never draw one again from its own change event: phones would open it a second time. */
export const pick = (name: string, list: [string, string][], now: string) =>
  html`<select class="in" name="${name}">${list.map(([v, t]) => html`<option value="${v}" ${v === now && raw('selected')}>${t}</option>`)}</select>`

/** A plain icon in a square, to start a row. */
export const itile = (i: Parameters<typeof ic>[0]) => html`<span class="itile">${ic(i)}</span>`

/** The tabs under a detail page's title, some with a count. Each is a real link. */
export const tabs = (base: string, now: string, list: [string, string, number?][]) =>
  html`<nav class="tabbar" aria-label="Sections">${list.map(([k, t, n]) => html`<a href="${base}${k && '/' + k}" data-nav ${k === now && raw('aria-current="page"')}>${t}${n !== undefined && html`<small class="num">${n}</small>`}</a>`)}</nav>`

/** The top of a detail page. The bar above it has the way back. */
export const heading = (icon: Html, title: string, sub: Html | string, side: Html | false = false) =>
  html`<header class="head big">${icon}<div class="two"><h1>${title}</h1><p class="mut">${sub}</p></div>${side}</header>`

/** One part of a page: what it is on the left, its settings on the right. */
export const part = (title: string, body: Html, note: Html | string = '', side: Html | false = false) =>
  html`<section class="sec"><div class="sech"><h2>${title}</h2>${note && html`<p class="mut">${note}</p>`}${side}</div><div class="secb">${body}</div></section>`

/** A part that is a list of things, or a line saying there are none. */
export const section = (title: string, rows: Html[], none = '', side: Html | false = false, note = '') =>
  part(title, html`<div class="box">${rows.length ? rows : html`<p class="none mut">${none}</p>`}</div>`, note, side)

interface List<T> {
  title: string
  /** The button that makes a new one. */
  add?: [string, () => unknown]
  items: T[]
  search: string
  /** Everything about an item that search looks at. */
  text: (x: T) => string
  heads: string[]
  cells: (x: T) => (Html | string)[]
  href?: (x: T) => string
  filters?: [string, (x: T) => boolean][]
  none: [string, string]
}
/** What was typed and chosen on each list, so going back finds it as it was. */
const kept = new Map<string, { q: string; f: number }>()

/** A page that is one searchable table. */
export function listPage<T>(view: HTMLElement, l: List<T>) {
  const at = kept.get(l.title) ?? { q: '', f: 0 }
  kept.set(l.title, at)
  put(
    view,
    html`<header class="head"><h1>${l.title}</h1>${l.add && html`<button class="btn pri" id="add">${ic('plus')}${l.add[0]}</button>`}</header>
    ${
      l.items.length
        ? html`<div class="tools"><label class="find">${ic('search')}<input type="search" id="q" placeholder="${l.search}" aria-label="${l.search}" value="${at.q}" autocomplete="off"></label>
      ${l.filters && html`<div class="seg" role="group" aria-label="Filter">${l.filters.map(([t], i) => html`<button data-filter="${i}" aria-pressed="${i === at.f}">${t}</button>`)}</div>`}</div>
      <div class="box scroll"><table><thead><tr>${l.heads.map(h => html`<th scope="col">${h}</th>`)}</tr></thead><tbody id="rows"></tbody></table><p class="none mut" id="nohits" role="status" hidden>No results</p></div>`
        : html`<div class="box empty"><h2>${l.none[0]}</h2><p class="mut">${l.none[1]}</p></div>`
    }`,
  )
  const add = maybe('#add', view)
  if (add) add.onclick = () => l.add?.[1]()
  if (!l.items.length) return
  const rows = $('#rows', view),
    q = $<HTMLInputElement>('#q', view)
  const fill = () => {
    const words = at.q.toLowerCase().split(/\s+/).filter(Boolean)
    const hits = l.items.filter(x => {
      const text = l.text(x).toLowerCase()
      return words.every(w => text.includes(w)) && (l.filters?.[at.f]?.[1](x) ?? true)
    })
    put(
      rows,
      hits.map(x => {
        const [first, ...rest] = l.cells(x),
          to = l.href?.(x)
        return html`<tr ${to && html`data-href="${to}"`}><td>${to ? html`<a href="${to}" data-nav>${first}</a>` : first}</td>${rest.map(c => html`<td>${c}</td>`)}</tr>`
      }),
    )
    $('#nohits', view).hidden = hits.length > 0
  }
  fill()
  q.oninput = () => {
    at.q = q.value
    fill()
  }
  $$('[data-filter]', view).forEach(
    b =>
      (b.onclick = () => {
        at.f = Number(b.dataset.filter)
        $$('[data-filter]', view).forEach(x => x.setAttribute('aria-pressed', String(x === b)))
        fill()
      }),
  )
  // The whole row is a target for the mouse. The link inside is what the keyboard and new tabs use.
  rows.onclick = e => {
    const t = e.target as Element,
      to = t.closest<HTMLElement>('tr')?.dataset.href
    if (to && !t.closest('a')) void show(to)
  }
}

/** Something that can be chosen in a picker. */
export interface Choice {
  id: number
  kind: 'group' | 'person' | 'app'
  name: string
  sub: string
  icon: Html
}
export const groupChoice = (g: Group): Choice => ({ id: g.id, kind: 'group', name: g.name, sub: g.description, icon: tile(g) })
export const personChoice = (p: Person): Choice => ({ id: p.id, kind: 'person', name: known(p), sub: p.username, icon: avatar(p.username) })
export const appChoice = (a: Badge & { id: number; category: string }): Choice => ({
  id: a.id,
  kind: 'app',
  name: a.name,
  sub: a.category,
  icon: face(a, true),
})
const kinds = { group: 'Groups', person: 'People', app: 'Apps' }

export const checks = (list: Choice[], on: (c: Choice) => boolean = () => false) =>
  list.map(
    c =>
      html`<label class="opt" data-text="${c.name} ${c.sub}">${c.icon}<span class="two"><b>${c.name}</b>${c.sub && html`<small class="mut">${c.sub}</small>`}</span><input type="checkbox" name="${c.kind}" value="${c.id}" ${on(c) && raw('checked')}></label>`,
  )
export const checked = (el: HTMLElement, kind: Choice['kind']) => $$<HTMLInputElement>(`input[name=${kind}]:checked`, el).map(i => Number(i.value))

/** A searchable list to choose from. `done` gets the ids picked of each kind. */
export function picker(title: string, action: string, list: Choice[], done: (ids: (kind: Choice['kind']) => number[]) => unknown) {
  const by = (['group', 'person', 'app'] as const).map(k => [k, list.filter(c => c.kind === k)] as const).filter(x => x[1].length)
  const d = dialog(
    title,
    list.length
      ? html`<form>${err}<label class="find">${ic('search')}<input type="search" id="pickq" placeholder="Search" aria-label="Search" autocomplete="off"></label>
      <div class="opts">${by.map(([k, l]) => html`<div>${by.length > 1 && html`<h3>${kinds[k]}</h3>`}${checks(l)}</div>`)}<p class="none mut" id="pickno" role="status" hidden>No results</p></div>
      ${foot(html`<button class="btn pri" disabled>${action}</button>`)}</form>`
      : html`<p class="mut">Everything is already assigned.</p>${foot(html`<button class="btn" id="ok">Close</button>`)}`,
  )
  const ok = maybe('#ok', d)
  if (ok) return void (ok.onclick = () => d.close())
  const form = $<HTMLFormElement>('form', d),
    q = $<HTMLInputElement>('#pickq', d),
    go = $<HTMLButtonElement>('.btn.pri', d)
  q.focus()
  q.oninput = () => {
    const t = q.value.trim().toLowerCase()
    $$('.opt', d).forEach(o => (o.hidden = !o.dataset.text!.toLowerCase().includes(t)))
    $$('.opts > div', d).forEach(g => (g.hidden = !maybe('.opt:not([hidden])', g)))
    $('#pickno', d).hidden = !!maybe('.opt:not([hidden])', d)
  }
  q.onkeydown = e => {
    if (e.key === 'Enter') e.preventDefault()
  }
  form.onchange = () => {
    const n = $$('.opt input:checked', d).length
    go.disabled = !n
    go.textContent = n ? `${action} ${n}` : action
  }
  onSubmit(form, () => done(k => checked(form, k)))
}

/** First and last name, side by side. `own` lets the browser fill in the person's own. */
export const nameFields = (p = { first: '', last: '' }, own = false) =>
  html`<div class="pair"><label class="f">First name<input class="in" name="first" value="${p.first}" maxlength="60" required autocomplete="${own ? 'given-name' : 'off'}"></label>
    <label class="f">Last name<input class="in" name="last" value="${p.last}" maxlength="60" autocomplete="${own ? 'family-name' : 'off'}" placeholder="Optional"></label></div>`
export const typedName = (form: HTMLFormElement) => ({ first: input(form, 'first').value.trim(), last: input(form, 'last').value.trim() })

/** Lets the rows of a box be dragged by their .grab, or moved with the arrow keys. The list is put in the new order,
 * and then `done` draws it again, with which grip had the focus if it was a key. */
export function reorder<T>(box: HTMLElement, list: T[], done: (at?: number) => unknown) {
  const rows = () => [...box.children] as HTMLElement[],
    all = rows()
  all.forEach((row, i) => {
    const grab = $('.grab', row)
    grab.onkeydown = e => {
      const to = i + ({ ArrowUp: -1, ArrowDown: 1 }[e.key] ?? 0)
      if (to === i || to < 0 || to >= list.length) return
      e.preventDefault()
      list.splice(to, 0, ...list.splice(i, 1))
      done(to)
    }
    grab.onpointerdown = e => {
      grab.setPointerCapture(e.pointerId)
      row.classList.add('moving')
      grab.onpointermove = m => {
        const over = rows().find(r => {
          const b = r.getBoundingClientRect()
          return r !== row && m.clientY > b.top + b.height * 0.3 && m.clientY < b.bottom - b.height * 0.3
        })
        if (!over) return
        const down = row.compareDocumentPosition(over) & Node.DOCUMENT_POSITION_FOLLOWING
        over[down ? 'after' : 'before'](row)
        grab.setPointerCapture(m.pointerId) // moving it on the page lets go
      }
      grab.onpointerup = grab.onpointercancel = () => {
        const order = rows().map(r => list[all.indexOf(r)]!)
        list.splice(0, list.length, ...order)
        done()
      }
    }
  })
}
