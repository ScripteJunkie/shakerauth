import { confirmed } from './again'
import { api, attempt } from './api'
import { directory, pickById, roleName, roles, type Directory } from './data'
import { copyable, dialog, foot, toggle, wireCopy } from './dialog'
import { onSubmit } from './gate'
import { checked, checks, groupChoice, listPage, nameFields, named, typedName } from './parts'
import { show } from './router'
import { user } from './state'
import type { Link, Person, Role } from './types'
import { $, avatar, cap, err, html, input, raw, when, known, maybe, toast } from './ui'

const joined = (p: Person) => p.password || p.passkeys > 0
const needsCode = (p: Person, d: { requireCode: boolean }) => p.password && !p.code && (p.requireCode || d.requireCode)
export const personStatus = (p: Person, d: { requireCode: boolean }) =>
  p.disabled
    ? html`<span class="pill bad">Disabled</span>`
    : !joined(p)
      ? html`<span class="pill warn">${p.inviteExpiry ? 'Invited' : 'Invite expired'}</span>`
      : needsCode(p, d)
        ? html`<span class="pill warn">Needs 2FA</span>`
        : html`<span class="pill ok">Active</span>`

export async function peopleList(view: HTMLElement) {
  const d = await directory()
  const custom = (p: Person) => pickById(d.groups, p.groups).filter(g => !g.builtin)
  listPage(view, {
    title: 'People',
    add: [
      'Add person',
      () =>
        attempt(null, async () => {
          await confirmed()
          newPerson(d)
        }),
    ],
    items: d.people,
    search: 'Search people',
    text: p => `${p.name} ${p.nickname} ${p.username} ${p.email} ${roleName(p.role)}`,
    heads: ['Name', 'Role', 'Groups', 'Last sign-in', 'Status'],
    cells: p => [
      named(avatar(p.username), known(p), p.username + (p.id === d.you ? ' (you)' : '')),
      roleName(p.role),
      custom(p).length ? html`<span class="tags">${custom(p).map(g => html`<span class="pill">${g.name}</span>`)}</span>` : html`<span class="mut">None</span>`,
      html`<span class="mut">${p.lastLogin ? cap(when(p.lastLogin)) : 'Never'}</span>`,
      personStatus(p, d),
    ],
    href: p => '/admin/people/' + p.id,
    filters: [
      ['All', () => true],
      ['Active', p => !p.disabled && joined(p)],
      ['Invited', p => !p.disabled && !joined(p)],
      ['Disabled', p => p.disabled],
    ],
    none: ['No people yet', 'Add someone to send them an invite link.'],
  })
}

/** Shows a link once, then goes to the person it's for. */
export function showLink(title: string, name: string, r: Link, then: () => unknown, why = '') {
  const until = new Date(r.expires * 1000).toLocaleString([], { weekday: 'long', hour: 'numeric', minute: '2-digit' })
  const d = dialog(
    title,
    html`${why && html`<p class="tip">${why}</p>`}<p class="mut">Send this to ${name} privately. It works once and expires ${until}.</p>${copyable('Link', r.link)}${foot(html`<button class="btn pri" id="ok">Done</button>`)}`,
  )
  wireCopy(d)
  $('#ok', d).onclick = () => d.close()
  d.addEventListener('close', () => void then(), { once: true })
}

/** Says what the chosen role can do. */
export const wireRole = (form: HTMLElement) => {
  const s = $<HTMLSelectElement>('[name=role]', form),
    say = () => ($('#rolehint', form).textContent = roles.find(r => r[0] === s.value)?.[2] ?? '')
  s.onchange = say
  say()
}
export const roleField = (now: Role, off = false) =>
  html`<label class="f">Role<select class="in" name="role" ${off && raw('disabled')}>${roles.map(([v, t]) => html`<option value="${v}" ${v === now && raw('selected')}>${t}</option>`)}</select><small class="mut" id="rolehint"></small></label>`

function newPerson(d: Directory) {
  const groups = d.groups.filter(g => !g.builtin),
    full = user().can.settings
  const box = dialog(
    'Add person',
    html`<form>${err}${nameFields()}
    <label class="f">Username<input class="in" name="username" maxlength="32" required autocomplete="off" autocapitalize="none" spellcheck="false"><small class="mut">Can't be changed later</small></label>
    <div class="pair"><label class="f">Email<input class="in" name="email" type="email" maxlength="254" autocomplete="off" placeholder="Optional"></label>
    <label class="f">Phone<input class="in" name="phone" type="tel" autocomplete="off" placeholder="Optional"></label></div>
    ${(d.canEmail || d.canText) && html`<label class="f">Invite<select class="in" name="send"><option value="">Create a link to share</option>${d.canEmail && html`<option value="email">Send by email</option>`}${d.canText && html`<option value="phone">Send by text</option>`}</select></label>`}
    ${full && roleField('member')}
    ${groups.length > 0 && html`<fieldset class="f"><legend>Groups</legend><div class="opts short">${checks(groups.map(groupChoice))}</div></fieldset>`}
    <div class="rows">${toggle('requireCode', d.requireCode, 'Require two-factor authentication', d.requireCode ? 'Required for everyone' : '', d.requireCode)}</div>
    ${foot(html`<button class="btn pri">Create invite link</button>`)}</form>`,
  )
  const form = $<HTMLFormElement>('form', box)
  if (full) wireRole(form)
  input(form, 'first').focus()
  // Typing an address is reason enough to send it there, until they choose for themselves.
  const send = maybe<HTMLSelectElement>('[name=send]', form)
  let chosen = false
  const say = () => ($('.btn.pri', form).textContent = send?.value ? 'Send invite' : 'Create invite link')
  if (send) {
    send.onchange = () => {
      chosen = true
      say()
    }
    form.oninput = e => {
      if (e.target === send) return // choosing sends this too, before its own event
      if (!chosen) send.value = d.canEmail && input(form, 'email').value ? 'email' : d.canText && input(form, 'phone').value ? 'phone' : ''
      say()
    }
  }
  onSubmit(form, async () => {
    const name = typedName(form)
    const r = await api<Link & { id: number; sent?: string; problem?: string }>('POST', '/api/people', {
      ...name,
      username: input(form, 'username').value.trim(),
      email: input(form, 'email').value,
      phone: input(form, 'phone').value,
      send: send?.value ?? '',
      role: full ? $<HTMLSelectElement>('[name=role]', form).value : 'member',
      requireCode: !d.requireCode && input(form, 'requireCode').checked,
      groups: checked(form, 'group'),
    })
    if (r.sent) {
      await show('/admin/people/' + r.id)
      return toast(`Invite sent to ${r.sent}`)
    }
    if (r.problem) toast(r.problem)
    showLink('Invite link', name.first, r, () => show('/admin/people/' + r.id))
  })
}
