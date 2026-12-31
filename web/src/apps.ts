import { api } from './api'
import { directory, pickById, plural, type Directory } from './data'
import { dialog, foot } from './dialog'
import { onSubmit } from './gate'
import { iconField, iconsOr, wireIcon } from './iconfield'
import { face } from './icons'
import { checked, checks, groupChoice, listPage, named } from './parts'
import { loadApps, show } from './router'
import { ssoKinds } from './sso'
import { suggest } from './suggest'
import type { AdminApp } from './types'
import { $, colors, err, host, html, input, toast } from './ui'

/** Who an app is assigned to, in a few words. */
const assigned = (a: AdminApp, d: Directory) => {
  const l = [...pickById(d.groups, a.groups).map(g => g.name), ...(a.people.length ? [plural(a.people.length, 'person', 'people')] : [])]
  return l.length ? html`<span class="tags">${l.map(t => html`<span class="pill">${t}</span>`)}</span>` : html`<span class="pill warn">Not assigned</span>`
}

export async function appList(view: HTMLElement) {
  const d = await directory()
  listPage(view, {
    title: 'Apps',
    add: ['Add app', () => iconsOr(() => newApp(d))],
    items: d.apps,
    search: 'Search apps',
    text: a => `${a.name} ${a.url} ${a.category}`,
    heads: ['App', 'Assigned to', 'Single sign-on'],
    cells: a => [
      named(face(a, true), a.name, host(a.url)),
      assigned(a, d),
      a.sso ? html`<span class="pill ok">${ssoKinds[a.sso]}</span>` : html`<span class="mut">Off</span>`,
    ],
    href: a => '/admin/apps/' + a.id,
    filters: [
      ['All', () => true],
      ['Not assigned', a => !a.groups.length && !a.people.length],
    ],
    none: ['No apps yet', 'Add an app, then assign it to groups or people.'],
  })
}

/** The fields shared by the new app dialog and the app's own page. */
export const appFields = (a: { name: string; url: string; category: string }) =>
  html`${iconField}<label class="f">Name<input class="in" name="name" value="${a.name}" maxlength="60" required autocomplete="off"></label>
  <label class="f">Address<input class="in" name="url" type="url" value="${a.url}" placeholder="https://app.example.com" required autocomplete="off"></label>
  <label class="f">Category<input class="in" name="category" value="${a.category}" maxlength="30" placeholder="Optional" autocomplete="off"></label>`
export const categoriesOf = (l: { category: string }[]) => [...new Set(l.map(a => a.category).filter(Boolean))]
export const appBody = (form: HTMLElement, a: { icon: string; color: string }) => ({
  name: input(form, 'name').value,
  url: input(form, 'url').value,
  category: input(form, 'category').value,
  icon: a.icon,
  color: a.icon.startsWith('glyph:') ? a.color : '',
})

export function newApp(d: Directory) {
  const a = { name: '', url: '', category: '', icon: 'glyph:app-window', color: colors[0]! }
  const box = dialog(
    'Add app',
    html`<form>${err}${appFields(a)}
    <fieldset class="f"><legend>Assign to</legend><div class="opts short">${checks(d.groups.map(groupChoice), c => d.groups.find(g => g.id === c.id)?.key === 'admins')}</div></fieldset>
    ${foot(html`<button class="btn pri">Add app</button>`)}</form>`,
  )
  const form = $<HTMLFormElement>('form', box),
    name = input(form, 'name')
  const ready = wireIcon(form, a, true, name)
  suggest(input(form, 'category'), categoriesOf(d.apps))
  name.focus()
  onSubmit(form, async () => {
    await ready()
    const made = await api<AdminApp>('POST', '/api/apps', { ...appBody(form, a), groups: checked(form, 'group'), people: [] })
    await loadApps()
    await show('/admin/apps/' + made.id)
    toast(`${made.name} added`)
  })
}
