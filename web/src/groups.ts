import { confirmed } from './again'
import { api, attempt } from './api'
import { canEdit, directory, pickById, plural, wanted, type Directory } from './data'
import { copyable, dialog, foot, row, wireCopy } from './dialog'
import { onSubmit } from './gate'
import { face } from './icons'
import { appChoice, heading, listPage, named, part, personChoice, picker, section, tabs, tile } from './parts'
import { draw, loadApps, show } from './router'
import { user } from './state'
import type { Group } from './types'
import { $, $$, avatar, err, html, ic, input, maybe, put, toast, twice, known } from './ui'

/** How a built-in group gets its members. */
const automatic = (g: Group) => (g.key === 'admins' ? 'Everyone with the Admin role' : 'Every account')
const about = (g: Group) => (g.builtin ? automatic(g) : g.description)

export async function groupList(view: HTMLElement) {
  const d = await directory()
  listPage(view, {
    title: 'Groups',
    add: [
      'New group',
      () =>
        attempt(null, async () => {
          await confirmed()
          newGroup()
        }),
    ],
    items: d.groups,
    search: 'Search groups',
    text: g => `${g.name} ${g.key} ${about(g)}`,
    heads: ['Group', 'Members', 'Apps'],
    cells: g => [named(tile(g), g.name, about(g)), String(g.people.length), String(g.apps.length)],
    href: g => '/admin/groups/' + g.id,
    none: ['No groups yet', 'Use groups to assign apps to several people at once.'],
  })
}

const fields = (g: { name: string; description: string }) =>
  html`<label class="f">Name<input class="in" name="name" value="${g.name}" maxlength="60" required autocomplete="off"></label>
  <label class="f">Description<input class="in" name="description" value="${g.description}" maxlength="200" placeholder="Optional" autocomplete="off"></label>`
const body = (f: HTMLElement) => ({ name: input(f, 'name').value, description: input(f, 'description').value })

function newGroup() {
  const d = dialog('New group', html`<form>${err}${fields({ name: '', description: '' })}${foot(html`<button class="btn pri">Create group</button>`)}</form>`)
  const form = $<HTMLFormElement>('form', d)
  input(form, 'name').focus()
  onSubmit(form, async () => {
    const g = await api<Group>('POST', '/api/groups', body(form))
    await show('/admin/groups/' + g.id)
    toast(`${g.name} created`)
  })
}

export async function groupPage(view: HTMLElement, id: number, tab: string) {
  const d = await directory(),
    g = wanted(d.groups, id, 'group')
  put(
    view,
    html`${heading(tile(g), g.name, about(g) || plural(g.people.length, 'member'), g.builtin && html`<span class="pill">Built-in</span>`)}
    ${tabs('/admin/groups/' + id, tab, [
      ['', 'Members', g.people.length],
      ['apps', 'Apps', g.apps.length],
      ['settings', 'Settings'],
    ])}<div class="stack" id="tab"></div>`,
  )
  const el = $('#tab', view)
  if (tab === 'settings') return settingsTab(el, g)
  const people = tab !== 'apps',
    can = people ? !g.builtin : user().can.apps
  // People managers can't change who has a role, or themselves, so they can't add or remove them here either.
  const members = pickById(d.people, g.people)
  put(
    el,
    people
      ? section(
          'Members',
          members.map(
            p =>
              html`<div class="row"><a href="/admin/people/${p.id}" data-nav>${named(avatar(p.username), known(p), p.username)}</a>${can && canEdit(p) && html`<button class="iconbtn" data-remove="${p.id}" aria-label="Remove ${known(p)}" title="Remove">${ic('x')}</button>`}</div>`,
          ),
          'No members yet',
          can && html`<button class="btn pri" id="add">${ic('plus')}Add members</button>`,
          g.builtin ? 'Members are added automatically.' : '',
        )
      : section(
          'Apps',
          pickById(d.apps, g.apps).map(
            a =>
              html`<div class="row">${named(face(a, true), a.name, a.category)}${can && html`<button class="iconbtn" data-remove="${a.id}" aria-label="Remove ${a.name}" title="Remove">${ic('x')}</button>`}</div>`,
          ),
          'No apps assigned',
          can && html`<button class="btn pri" id="add">${ic('plus')}Assign apps</button>`,
        ),
  )
  if (!can) return
  const what = people ? 'people' : 'apps'
  const save = async (ids: number[], done: string) => {
    await api('PUT', `/api/groups/${g.id}/${what}`, { [what]: ids })
    await loadApps()
    await draw()
    toast(done)
  }
  $('#add', el).onclick = () => (people ? addMembers(g, d, save) : addApps(g, d, save))
  $$<HTMLButtonElement>('[data-remove]', el).forEach(
    b =>
      (b.onclick = () =>
        attempt(b, () =>
          save(
            g[what].filter(x => x !== Number(b.dataset.remove)),
            'Removed',
          ),
        )),
  )
}
type Save = (ids: number[], done: string) => Promise<void>
const addMembers = (g: Group, d: Directory, save: Save) =>
  picker(`Add members to ${g.name}`, 'Add', d.people.filter(p => !g.people.includes(p.id) && canEdit(p)).map(personChoice), ids =>
    save([...g.people, ...ids('person')], 'Members added'),
  )
const addApps = (g: Group, d: Directory, save: Save) =>
  picker(`Assign apps to ${g.name}`, 'Assign', d.apps.filter(a => !g.apps.includes(a.id)).map(appChoice), ids =>
    save([...g.apps, ...ids('app')], 'Apps assigned'),
  )

function settingsTab(el: HTMLElement, g: Group) {
  const key =
    g.key === 'everyone'
      ? row('Group key', 'Not sent to apps, because it includes everyone who can sign in.')
      : html`${copyable('Group key', g.key)}<p class="mut">Apps with single sign-on receive this in <code>groups</code>. ${!g.builtin && "It doesn't change if you rename the group."}</p>`
  put(
    el,
    g.builtin
      ? html`${part('Membership', row(automatic(g), 'Updated automatically'))}${part('Single sign-on', key)}`
      : html`${part('Details', html`<form>${err}${fields(g)}<div class="acts"><button class="btn pri">Save changes</button></div></form>`)}${part('Single sign-on', key)}
      ${part('Delete', row('Delete group', 'Members lose the apps they only had through this group.', html`<button class="btn danger" id="del">Delete</button>`))}`,
  )
  wireCopy(el)
  const form = maybe<HTMLFormElement>('form', el)
  if (!form) return
  onSubmit(form, async () => {
    await api('PUT', '/api/groups/' + g.id, body(form))
    await draw()
    toast('Saved')
  })
  twice($('#del', el), 'Confirm delete', b =>
    attempt(b, async () => {
      await api('DELETE', '/api/groups/' + g.id)
      await loadApps()
      await show('/admin/groups')
      toast(`${g.name} deleted`)
    }),
  )
}
