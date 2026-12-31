import { confirmed } from './again'
import { api, attempt } from './api'
import { codeRows, contactRows, wireCodes, wireContact } from './contact'
import { backupRow, showCodes, wireBackup } from './backup'
import { roleName } from './data'
import { dialog, foot, row, toggle } from './dialog'
import { codeSetup, onCode, onPassword, onSubmit, passwordFields } from './gate'
import { heading, itile, nameFields, named, typedName, part, section } from './parts'
import { launcher, showClock } from './launcher'
import { look, saveLook } from './look'
import { addPasskey } from './passkey'
import { draw, load } from './router'
import { linkRows, wireLinks } from './social'
import { user } from './state'
import type { Account, NewCode } from './types'
import { $, $$, Html, avatar, device, err, html, ic, input, maybe, put, toast, twice, when, known } from './ui'
import { refresh } from './widgets'

const title = (t: string) => html`<header class="head"><h1>${t}</h1></header>`
const remove = (b: HTMLElement | null, path: string, done: string) =>
  twice(b, 'Confirm remove', b =>
    attempt(b, async () => {
      await api('DELETE', path)
      await draw()
      toast(done)
    }),
  )
const press = (view: HTMLElement, id: string, fn: () => unknown) => {
  const b = maybe<HTMLButtonElement>(id, view)
  if (b) b.onclick = () => attempt(b, fn)
}

export async function profile(view: HTMLElement) {
  const me = user(),
    a = await api<Account>('GET', '/api/account')
  put(
    view,
    html`${heading(avatar(me.username), known(me), me.username, html`<span class="pill">${roleName(me.role)}</span>`)}<div class="stack">
    ${part(
      'Profile',
      html`<form>${err}${nameFields(me, true)}
      <div class="pair"><label class="f">Display name<input class="in" name="nickname" value="${me.nickname}" maxlength="40" autocomplete="nickname" placeholder="Optional"></label>
      <label class="f">Username<input class="in" value="${me.username}" disabled></label></div><div class="acts"><button class="btn pri">Save changes</button></div></form>`,
      'Shared with apps you sign in to.',
    )}
    ${section('Contact', contactRows(a), '', html`<p class="mut">Shared with apps that ask for it.</p>`)}</div>`,
  )
  onSubmit($<HTMLFormElement>('form', view), async f => {
    await api('PUT', '/api/account', { ...typedName(f), nickname: input(f, 'nickname').value })
    await load()
    await draw()
    toast('Saved')
  })
  wireContact(view, a)
}
const status = (on: boolean, yes: string, no: string) => (on ? html`<span class="pill ok">${yes}</span>` : html`<span class="pill">${no}</span>`)
const method = (i: Parameters<typeof itile>[0], name: string, sub: string, side: Html) => html`<div class="row">${named(itile(i), name, sub)}${side}</div>`

export async function security(view: HTMLElement) {
  const a = await api<Account>('GET', '/api/account')
  put(
    view,
    html`${title('Security')}<div class="stack">
    ${section('Sign-in', [
      method('lock', 'Password', '', html`${status(a.password, 'Set', 'Not set')}<button class="btn" id="setpw">${a.password ? 'Change' : 'Set up'}</button>`),
      ...(a.password
        ? [
            method(
              'shield',
              a.messageCodes ? 'Authenticator app' : 'Two-factor authentication',
              [a.messageCodes && 'Recommended for two-factor authentication', a.codeRequired && 'Required by an admin'].filter(Boolean).join('. '),
              html`${status(a.code, 'On', 'Off')}<button class="btn" id="setcode">${a.code ? 'Change' : 'Set up'}</button>`,
            ),
            ...codeRows(a),
            ...backupRow(a),
          ]
        : []),
    ])}
    ${section(
      'Passkeys',
      a.passkeys.map(p =>
        method(
          'passkey',
          p.name,
          `Added ${when(p.created)}${p.lastUsed ? `, last used ${when(p.lastUsed)}` : ''}`,
          html`${p.id === a.passkeyHere && html`<span class="pill">This device</span>`}<button class="btn danger" data-rmpk="${p.id}">Remove</button>`,
        ),
      ),
      'No passkeys',
      html`<button class="btn" id="addpk">${ic('plus')}Add passkey</button>`,
    )}
    ${linkRows(a)}</div>`,
  )
  wireCodes(view)
  wireBackup(view, a)
  wireLinks(view)
  press(view, '#addpk', async () => {
    await confirmed()
    await addPasskey()
    await draw()
    toast('Passkey added')
  })
  $$('[data-rmpk]', view).forEach(b => remove(b, '/api/account/passkeys/' + b.dataset.rmpk, 'Passkey removed'))
  press(view, '#setcode', async () => {
    await confirmed()
    const o = await api<NewCode>('POST', '/api/account/code/begin')
    const d = dialog(
      'Two-factor authentication',
      html`<form>${codeSetup(o)}${foot(html`${a.code && (!a.codeRequired || a.email.codes || a.phone.codes) && html`<button type="button" class="btn danger left" id="rmcode">Remove</button>`}<button class="btn pri">Verify</button>`)}</form>`,
    )
    remove(maybe('#rmcode', d), '/api/account/code', 'Two-factor authentication removed')
    onCode($<HTMLFormElement>('form', d), async codes => {
      await draw()
      toast('Two-factor authentication set up')
      if (codes) showCodes(codes)
    })
  })
  press(view, '#setpw', async () => {
    await confirmed()
    const d = dialog(
      a.password ? 'Change password' : 'Set password',
      html`<form>${err}${passwordFields()}${foot(html`${a.password && html`<button type="button" class="btn danger left" id="rmpw">Remove password</button>`}<button class="btn pri">Save</button>`)}</form>`,
    )
    remove(maybe('#rmpw', d), '/api/account/password', 'Password removed')
    onPassword($<HTMLFormElement>('form', d), async () => {
      await load()
      await draw()
      toast('Password saved')
    })
  })
}

export async function preferences(view: HTMLElement) {
  const seg = (name: string, key: 'hours' | 'units', list: [string, string][]) =>
    row(
      name,
      false,
      html`<div class="seg" role="group" aria-label="${name}">${list.map(([v, t]) => html`<button data-set="${key}" value="${v}" aria-pressed="${look[key] === v}">${t}</button>`)}</div>`,
    )
  put(
    view,
    html`${title('Preferences')}<div class="stack">${part(
      'Region',
      html`${seg('Time format', 'hours', [
        ['', 'Auto'],
        ['12', '12-hour'],
        ['24', '24-hour'],
      ])}${seg('Temperature', 'units', [
        ['', 'Auto'],
        ['c', '°C'],
        ['f', '°F'],
      ])}`,
    )}${part('Home page', html`${toggle('search', !look.hideSearch, 'Show search')}${toggle('newtab', look.newTab, 'Open apps in a new tab')}`)}</div>`,
  )
  const tabs = input(view, 'newtab')
  tabs.onchange = () => {
    look.newTab = tabs.checked
    saveLook()
  }
  const search = input(view, 'search')
  search.onchange = () => {
    look.hideSearch = !search.checked
    saveLook()
    if (maybe('#home')) launcher()
  }
  $$<HTMLButtonElement>('[data-set]', view).forEach(
    b =>
      (b.onclick = () => {
        Object.assign(look, { [b.dataset.set!]: b.value })
        $$<HTMLButtonElement>(`[data-set=${b.dataset.set}]`, view).forEach(x => x.setAttribute('aria-pressed', String(x === b)))
        saveLook()
        showClock()
        refresh()
      }),
  )
}

export async function devices(view: HTMLElement) {
  const { sessions } = await api<Account>('GET', '/api/account')
  put(
    view,
    html`${title('Devices')}<div class="stack">${section(
      'Signed in',
      sessions.map(s =>
        method(
          /iPhone|Android/.test(s.agent) ? 'phone' : 'laptop',
          device(s.agent),
          `${s.ip}, active ${when(s.lastSeen)}`,
          html`${s.current && html`<span class="pill ok">This device</span>`}`,
        ),
      ),
      '',
      sessions.length > 1 && html`<button class="btn" id="others">Sign out other devices</button>`,
    )}</div>`,
  )
  press(view, '#others', async () => {
    await api('DELETE', '/api/account/sessions')
    await draw()
    toast('Other devices signed out')
  })
}
