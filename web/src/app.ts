import { api, attempt } from './api'
import { appBody, appFields, categoriesOf } from './apps'
import { directory, pickById, plural, wanted, type Directory } from './data'
import { row } from './dialog'
import { onSubmit } from './gate'
import { loadIcons, wireIcon } from './iconfield'
import { face } from './icons'
import { groupChoice, heading, named, part, personChoice, picker, section, tabs, tile } from './parts'
import { draw, loadApps, show } from './router'
import { ssoTab } from './sso'
import { suggest } from './suggest'
import { widgetTab } from './connect'
import type { AdminApp } from './types'
import { $, $$, avatar, colors, err, host, html, ic, input, put, toast, twice, known } from './ui'

export async function appPage(view: HTMLElement, id: number, tab: string) {
  const d = await directory(),
    app = wanted(d.apps, id, 'app')
  put(
    view,
    html`${heading(face(app), app.name, host(app.url), html`<a class="btn" href="${app.url}" target="_blank" rel="noopener">${ic('open')}Open</a>`)}
    ${tabs('/admin/apps/' + id, tab, [
      ['', 'Overview'],
      ['access', 'Access', app.groups.length + app.people.length],
      ['sso', 'Single sign-on'],
      ['widget', 'Widgets'],
    ])}<div class="stack" id="tab"></div>`,
  )
  const el = $('#tab', view)
  await (tab === 'access' ? accessTab(el, app, d) : tab === 'sso' ? ssoTab(el, app) : tab === 'widget' ? widgetTab(el, app) : overview(el, app, d))
}

async function overview(el: HTMLElement, app: AdminApp, d: Directory) {
  await loadIcons()
  const a = { ...app, color: app.color || colors[0]! }
  put(
    el,
    html`${part('Details', html`<form>${err}${appFields(app)}<div class="acts"><button class="btn pri">Save changes</button></div></form>`)}
    ${part('Delete', row('Delete app', 'Removes it from ShakerAuth, including its single sign-on.', html`<button class="btn danger" id="rm">Delete</button>`))}`,
  )
  const form = $<HTMLFormElement>('form', el)
  wireIcon(form, a, false, input(form, 'name'))
  suggest(input(form, 'category'), categoriesOf(d.apps))
  onSubmit(form, async () => {
    await api('PUT', '/api/apps/' + app.id, appBody(form, a))
    await loadApps()
    await draw()
    toast('Saved')
  })
  twice($('#rm', el), 'Confirm delete', b =>
    attempt(b, async () => {
      await api('DELETE', '/api/apps/' + app.id)
      await loadApps()
      await show('/admin/apps')
      toast(`${app.name} deleted`)
    }),
  )
}

function accessTab(el: HTMLElement, app: AdminApp, d: Directory) {
  const groups = pickById(d.groups, app.groups),
    people = pickById(d.people, app.people),
    reach = new Set([...app.people, ...groups.flatMap(g => g.people)]).size
  const remove = (kind: string, id: number, name: string) =>
    html`<button class="iconbtn" data-unassign="${kind}-${id}" aria-label="Remove ${name}" title="Remove">${ic('x')}</button>`
  const rows = [
    ...groups.map(g => html`<div class="row">${named(tile(g), g.name, plural(g.people.length, 'member'))}${remove('group', g.id, g.name)}</div>`),
    ...people.map(p => html`<div class="row">${named(avatar(p.username), known(p), p.username)}${remove('person', p.id, known(p))}</div>`),
  ]
  put(
    el,
    section(
      'Assigned to',
      rows,
      'Not assigned. No one can open this app.',
      html`<button class="btn pri" id="assign">${ic('plus')}Assign</button>`,
      reach ? `${plural(reach, 'person', 'people')} can open this app` : '',
    ),
  )
  const save = async (g: number[], p: number[], done: string) => {
    await api('PUT', `/api/apps/${app.id}/access`, { groups: g, people: p })
    await loadApps()
    await draw()
    toast(done)
  }
  $('#assign', el).onclick = () =>
    picker(
      `Assign ${app.name}`,
      'Assign',
      [
        ...d.groups.filter(g => !app.groups.includes(g.id)).map(groupChoice),
        ...d.people.filter(p => !app.people.includes(p.id) && !p.disabled).map(personChoice),
      ],
      ids => save([...app.groups, ...ids('group')], [...app.people, ...ids('person')], 'Assigned'),
    )
  $$<HTMLButtonElement>('[data-unassign]', el).forEach(
    b =>
      (b.onclick = () => {
        const [kind, n] = b.dataset.unassign!.split('-'),
          less = (l: number[], k: string) => (k === kind ? l.filter(x => x !== Number(n)) : l)
        void attempt(b, () => save(less(app.groups, 'group'), less(app.people, 'person'), 'Removed'))
      }),
  )
}
