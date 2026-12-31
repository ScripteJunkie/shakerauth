import { api, attempt } from './api'
import { access, canEdit, directory, plural, roleName, wanted, type Directory } from './data'
import { row, toggle } from './dialog'
import { onSubmit } from './gate'
import { face } from './icons'
import { appChoice, groupChoice, heading, nameFields, named, part, picker, section, tabs, tile, typedName } from './parts'
import { personStatus, roleField, showLink, wireRole } from './people'
import { draw, load, loadApps, show } from './router'
import { user } from './state'
import type { Link, Person } from './types'
import { $, $$, avatar, err, html, ic, input, maybe, put, toast, twice, when, known } from './ui'

export async function personPage(view: HTMLElement, id: number, tab: string) {
  const d = await directory(),
    p = wanted(d.people, id, 'person')
  put(
    view,
    html`${heading(avatar(p.username), known(p), p.username, personStatus(p, d))}
    ${tabs('/admin/people/' + id, tab, [
      ['', 'Profile'],
      ['access', 'Access', access(d, p).length],
      ['security', 'Security'],
    ])}
    ${!canEdit(p) && html`<p class="tip">${p.id === d.you ? 'An admin has to make changes to your account here.' : `Only an admin can change ${p.name}'s account.`}</p>`}<div class="stack" id="tab"></div>`,
  )
  const el = $('#tab', view)
  if (tab === 'access') accessTab(el, p, d)
  else if (tab === 'security') security(el, p, d)
  else profile(el, p, d)
}

/** Changes some details and leaves the rest. Someone changing themselves might need to set something up first. */
async function save(p: Person, change: Partial<Person>, done: string) {
  const { first, last, role, disabled, requireCode } = { ...p, ...change }
  const contact = Object.fromEntries((['nickname', 'email', 'phone'] as const).filter(k => change[k] !== undefined).map(k => [k, change[k]]))
  const r = await api<Partial<Link>>('PUT', '/api/people/' + p.id, { first, last, role, disabled, requireCode, ...contact })
  await load()
  await draw()
  if (r.link)
    showLink('Invite link', p.name, r as Link, draw, 'A people manager had set up this account, so its password, passkeys and connected accounts were removed.')
  else toast(done)
}

function profile(el: HTMLElement, p: Person, d: Directory) {
  const you = p.id === d.you,
    can = canEdit(p),
    full = user().can.settings
  if (!can)
    return put(
      el,
      part(
        'Profile',
        html`${row('First name', p.first)}${p.last && row('Last name', p.last)}${p.nickname && row('Display name', p.nickname)}${row('Username', p.username)}${p.email && row('Email', p.email)}${p.phone && row('Phone', p.phone)}${row('Role', roleName(p.role))}`,
      ),
    )
  put(
    el,
    html`${part(
      'Profile',
      html`<form>${err}${nameFields(p)}
    <div class="pair"><label class="f">Display name<input class="in" name="nickname" value="${p.nickname}" maxlength="40" autocomplete="off" placeholder="Optional"></label>
    <label class="f">Username<input class="in" value="${p.username}" disabled></label></div>
    <div class="pair"><label class="f">Email<input class="in" name="email" type="email" value="${p.email}" maxlength="254" autocomplete="off" placeholder="Optional">${p.email && html`<small class="mut">${p.emailVerified ? 'Verified' : 'Not verified'}</small>`}</label>
    <label class="f">Phone<input class="in" name="phone" type="tel" value="${p.phone}" autocomplete="off" placeholder="Optional">${p.phone && html`<small class="mut">${p.phoneVerified ? 'Verified' : 'Not verified'}</small>`}</label></div>${full && roleField(p.role, you)}<div class="acts"><button class="btn pri">Save changes</button></div></form>`,
    )}
    ${
      !you &&
      part(
        'Account',
        html`${row(p.disabled ? 'Enable account' : 'Disable account', p.disabled ? 'Lets them sign in again.' : 'Signs them out and blocks sign-in. Sessions already open in other apps may continue.', html`<button class="btn" id="disable">${p.disabled ? 'Enable' : 'Disable'}</button>`)}
      ${row('Delete account', "Accounts in other apps aren't deleted.", html`<button class="btn danger" id="del">Delete</button>`)}`,
      )
    }`,
  )
  const form = $<HTMLFormElement>('form', el)
  if (full) wireRole(form)
  onSubmit(form, () =>
    save(
      p,
      {
        ...typedName(form),
        nickname: input(form, 'nickname').value,
        email: input(form, 'email').value,
        phone: input(form, 'phone').value,
        role: full ? ($<HTMLSelectElement>('[name=role]', form).value as Person['role']) : p.role,
      },
      'Saved',
    ),
  )
  const off = (b: HTMLButtonElement) => attempt(b, () => save(p, { disabled: !p.disabled }, p.disabled ? 'Account enabled' : 'Account disabled'))
  if (p.disabled) $<HTMLButtonElement>('#disable', el).onclick = e => off(e.currentTarget as HTMLButtonElement)
  else twice(maybe('#disable', el), 'Confirm disable', off)
  twice(maybe('#del', el), 'Confirm delete', b =>
    attempt(b, async () => {
      await api('DELETE', '/api/people/' + p.id)
      await show('/admin/people')
      toast(`${p.name} deleted`)
    }),
  )
}

function accessTab(el: HTMLElement, p: Person, d: Directory) {
  const can = canEdit(p),
    canApps = user().can.apps,
    mine = d.groups.filter(g => g.people.includes(p.id)),
    apps = access(d, p)
  put(
    el,
    html`${section(
      'Groups',
      mine.map(
        g =>
          html`<div class="row">${named(tile(g), g.name, g.builtin ? 'Automatic' : g.description || plural(g.apps.length, 'app'))}${can && !g.builtin && html`<button class="iconbtn" data-ungroup="${g.id}" aria-label="Remove from ${g.name}" title="Remove">${ic('x')}</button>`}</div>`,
      ),
      '',
      can && html`<button class="btn" id="group">${ic('plus')}Add to group</button>`,
    )}
    ${section(
      'Apps',
      apps.map(
        ({ app, via, direct }) =>
          html`<div class="row" data-app-row="${app.id}">${named(face(app, true), app.name, [direct && 'Assigned directly', via.length && 'via ' + via.map(g => g.name).join(', ')].filter(Boolean).join(', '))}${canApps && direct && html`<button class="iconbtn" data-unapp="${app.id}" aria-label="Remove ${app.name}" title="Remove direct assignment">${ic('x')}</button>`}</div>`,
      ),
      'No apps assigned',
      canApps && html`<button class="btn" id="assign">${ic('plus')}Assign app</button>`,
    )}`,
  )
  const put2 = async (what: 'groups' | 'apps', ids: number[], done: string) => {
    await api('PUT', `/api/people/${p.id}/${what}`, { [what]: ids })
    await loadApps()
    await draw()
    toast(done)
  }
  const g = maybe('#group', el)
  if (g)
    g.onclick = () => {
      const left = d.groups.filter(x => !x.builtin && !p.groups.includes(x.id))
      if (!d.groups.some(x => !x.builtin)) return void show('/admin/groups')
      picker(`Add ${p.name} to groups`, 'Add', left.map(groupChoice), ids => put2('groups', [...p.groups, ...ids('group')], 'Added'))
    }
  const a = maybe('#assign', el)
  if (a)
    a.onclick = () =>
      picker(`Assign apps to ${p.name}`, 'Assign', d.apps.filter(x => !p.apps.includes(x.id)).map(appChoice), ids =>
        put2('apps', [...p.apps, ...ids('app')], 'Assigned'),
      )
  $$<HTMLButtonElement>('[data-ungroup]', el).forEach(
    b =>
      (b.onclick = () =>
        attempt(b, () =>
          put2(
            'groups',
            p.groups.filter(x => x !== Number(b.dataset.ungroup)),
            'Removed',
          ),
        )),
  )
  $$<HTMLButtonElement>('[data-unapp]', el).forEach(
    b =>
      (b.onclick = () =>
        attempt(b, () =>
          put2(
            'apps',
            p.apps.filter(x => x !== Number(b.dataset.unapp)),
            'Removed',
          ),
        )),
  )
}

function security(el: HTMLElement, p: Person, d: Directory) {
  const you = p.id === d.you,
    can = canEdit(p),
    joined = p.password || p.passkeys > 0
  // Once someone has an account, links only go to addresses they've verified.
  const ways = (
    [
      ['email', 'Email link', d.canEmail && p.email && (!joined || p.emailVerified)],
      ['phone', 'Text link', d.canText && p.phone && (!joined || p.phoneVerified)],
    ] as const
  ).filter(w => w[2])
  put(
    el,
    html`${part('Sign-in methods', html`${row('Password', p.password ? 'Set' : 'Not set')}${row('Two-factor authentication', p.code ? 'Set up' : 'Not set up')}${row('Passkeys', p.passkeys ? plural(p.passkeys, 'passkey') : 'None')}${row('Last sign-in', p.lastLogin ? when(p.lastLogin) : 'Never')}`)}
    ${
      can &&
      part(
        'Controls',
        html`${toggle('requireCode', p.requireCode || d.requireCode, 'Require two-factor authentication', d.requireCode ? 'Required for everyone in Settings' : "Applies to passwords. Passkeys don't need it.", d.requireCode)}
      ${!you && !p.disabled && row(joined ? 'Recovery link' : 'Invite link', joined ? 'Lets them sign in once to reset their password or passkey.' : p.inviteExpiry ? `Expires ${new Date(p.inviteExpiry * 1000).toLocaleDateString([], { weekday: 'long' })}. A new link replaces it.` : 'The last link expired.', html`<span class="btns">${ways.map(([c, t]) => html`<button class="btn" data-send="${c}">${t}</button>`)}<button class="btn" id="lk">Create link</button></span>`)}
      ${row('Sessions', you ? 'Signs you out on your other devices.' : 'Signs them out of ShakerAuth on every device.', html`<button class="btn" id="ends">Sign out</button>`)}`,
      )
    }`,
  )
  if (!can) return
  const code = input(el, 'requireCode')
  code.id = 'requireCode'
  code.onchange = () =>
    void attempt(code, async () => {
      try {
        await save(p, { requireCode: code.checked }, 'Saved')
      } catch (e) {
        code.checked = !code.checked
        throw e
      }
    })
  const lk = maybe<HTMLButtonElement>('#lk', el)
  if (lk)
    lk.onclick = () =>
      attempt(lk, async () => showLink(joined ? 'Recovery link' : 'Invite link', p.name, await api<Link>('POST', `/api/people/${p.id}/link`), draw))
  $$<HTMLButtonElement>('[data-send]', el).forEach(
    b =>
      (b.onclick = () =>
        attempt(b, async () => {
          const by = b.dataset.send as 'email' | 'phone'
          await api('POST', `/api/people/${p.id}/send`, { by })
          await draw()
          toast(`Sent to ${p[by]}`)
        })),
  )
  const ends = $<HTMLButtonElement>('#ends', el)
  ends.onclick = () =>
    attempt(ends, async () => {
      await api('POST', `/api/people/${p.id}/signout`)
      toast(you ? 'Signed out on your other devices' : `${p.name} signed out`)
    })
}
