import { confirmed } from './again'
import { api, attempt } from './api'
import { copyable, dialog, foot, row, wireCopy } from './dialog'
import { arrive, onSubmit, signIn, signInFor, waitingFor } from './gate'
import { signedInBy } from './links'
import { named, part, section } from './parts'
import { draw, isPage, load } from './router'
import { state } from './state'
import type { Account, Provider, Settings, SignedIn } from './types'
import { $, $$, Html, err, html, input, maybe, raw, toast, twice, when } from './ui'

// Signing in with Google or GitHub: the buttons, coming back, connecting an account, and an admin setting it up.

export type ProviderId = 'google' | 'github'
const all: [ProviderId, string][] = [
  ['google', 'Google'],
  ['github', 'GitHub'],
]
const nameOf = (id: ProviderId) => all.find(p => p[0] === id)![1]

// Their own logos, unchanged, as their brand guidelines ask.
const marks: Record<ProviderId, Html> = {
  google: raw(
    '<svg class="brand" viewBox="0 0 48 48" aria-hidden="true"><path fill="#EA4335" d="M24 9.5c3.54 0 6.71 1.22 9.21 3.6l6.85-6.85C35.9 2.38 30.47 0 24 0 14.62 0 6.51 5.38 2.56 13.22l7.98 6.19C12.43 13.72 17.74 9.5 24 9.5z"/><path fill="#4285F4" d="M46.98 24.55c0-1.57-.15-3.09-.38-4.55H24v9.02h12.94c-.58 2.96-2.26 5.48-4.78 7.18l7.73 6c4.51-4.18 7.09-10.36 7.09-17.65z"/><path fill="#FBBC05" d="M10.53 28.59c-.48-1.45-.76-2.99-.76-4.59s.27-3.14.76-4.59l-7.98-6.19C.92 16.46 0 20.12 0 24c0 3.88.92 7.54 2.56 10.78l7.97-6.19z"/><path fill="#34A853" d="M24 48c6.48 0 11.93-2.13 15.89-5.81l-7.73-6c-2.15 1.45-4.92 2.3-8.16 2.3-6.26 0-11.57-4.22-13.47-9.91l-7.98 6.19C6.51 42.62 14.62 48 24 48z"/></svg>',
  ),
  github: raw(
    '<svg class="brand" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M10.226 17.284c-2.965-.36-5.054-2.493-5.054-5.256 0-1.123.404-2.336 1.078-3.144-.292-.741-.247-2.314.09-2.965.898-.112 2.111.36 2.83 1.01.853-.269 1.752-.404 2.853-.404 1.1 0 1.999.135 2.807.382.696-.629 1.932-1.1 2.83-.988.315.606.36 2.179.067 2.942.72.854 1.101 2 1.101 3.167 0 2.763-2.089 4.852-5.098 5.234.763.494 1.28 1.572 1.28 2.807v2.336c0 .674.561 1.056 1.235.786 4.066-1.55 7.255-5.615 7.255-10.646C23.5 6.188 18.334 1 11.978 1 5.62 1 .5 6.188.5 12.545c0 4.986 3.167 9.12 7.435 10.669.606.225 1.19-.18 1.19-.786V20.63a2.9 2.9 0 0 1-1.078.224c-1.483 0-2.359-.808-2.987-2.313-.247-.607-.517-.966-1.034-1.033-.27-.023-.359-.135-.359-.27 0-.27.45-.471.898-.471.652 0 1.213.404 1.797 1.235.45.651.921.943 1.483.943.561 0 .92-.202 1.437-.719.382-.381.674-.718.944-.943"/></svg>',
  ),
}
const tile = (id: ProviderId) => html`<span class="itile">${marks[id]}</span>`

// ---- going there and back

const back = 'signin-back'
/** Leaves for the provider. The page to come back to waits in this tab. */
async function leave(path: string) {
  const { url } = await api<{ url: string }>('POST', path)
  try {
    sessionStorage.setItem(back, location.pathname + location.search)
  } catch {
    /* storage is optional */
  }
  location.assign(url)
  await new Promise(() => {}) // the button stays busy until the page is gone
}

export const socialButtons = () =>
  all
    .filter(([id]) => state.providers.includes(id))
    .map(([id, name]) => html`<button type="button" class="btn" data-social="${id}">${marks[id]}Continue with ${name}</button>`)
export const wireSocial = (place: HTMLElement | null) =>
  $$<HTMLButtonElement>('[data-social]').forEach(b => (b.onclick = () => attempt(b, () => leave(`/api/login/${b.dataset.social}/begin`), place)))

/** Where the provider sends people back to. */
export const cameBack = () => /^\/signin\/(google|github)$/.exec(location.pathname)?.[1] as ProviderId | undefined

/** Puts back the address they left from. It only ever becomes one of this site's own pages. */
function restore() {
  let to = ''
  try {
    to = sessionStorage.getItem(back) ?? ''
    sessionStorage.removeItem(back)
  } catch {
    /* storage is optional */
  }
  const [path = '', query = ''] = to.split('?'),
    id = path === '/signin' && new URLSearchParams(query).get('for')
  history.replaceState(null, '', id ? '/signin?for=' + encodeURIComponent(id) : isPage(path) ? path : '/')
}

export async function finishSocial(id: ProviderId) {
  const q = new URLSearchParams(location.search),
    connecting = !!state.me
  restore() // first, so the code isn't in the address any more
  const say = async (text: string) => {
    if (connecting) {
      await draw()
      return toast(text)
    }
    const app = waitingFor()
    if (app) await signInFor(app)
    else signIn()
    const place = maybe('#gate .err')
    if (!place) return
    place.textContent = text
    place.hidden = false
  }
  if (q.get('error') === 'access_denied') return say(`${nameOf(id)} sign-in was canceled.`)
  let r: SignedIn
  try {
    r = await api<SignedIn>('POST', `/api/login/${id}/finish`, { code: q.get('code') ?? '', state: q.get('state') ?? '' })
  } catch (e) {
    return say(e instanceof Error ? e.message : String(e))
  }
  if (r.connected) {
    await draw()
    return toast(`${nameOf(id)} connected`)
  }
  if (!r.code) return arrive()
  await signedInBy(r)
}

// ---- Account > Security

export const linkRows = (a: Account) => {
  const rows = all
    .filter(([id]) => state.providers.includes(id) || a.links.some(l => l.provider === id))
    .map(([id, name]) => {
      const l = a.links.find(l => l.provider === id)
      return html`<div class="row">${named(tile(id), name, l ? [l.name, l.lastUsed && `last used ${when(l.lastUsed)}`].filter(Boolean).join(', ') : 'Not connected')}${
        l ? html`<button class="btn danger" data-unlink="${id}">Disconnect</button>` : html`<button class="btn" data-link="${id}">Connect</button>`
      }</div>`
    })
  return rows.length > 0 && section('Connected accounts', rows)
}
export function wireLinks(view: HTMLElement) {
  $$<HTMLButtonElement>('[data-link]', view).forEach(b => (b.onclick = () => attempt(b, () => leave('/api/account/links/' + b.dataset.link))))
  $$('[data-unlink]', view).forEach(b =>
    twice(b, 'Confirm disconnect', x =>
      attempt(x, async () => {
        await api('DELETE', '/api/account/links/' + b.dataset.unlink)
        await draw()
        toast(`${nameOf(b.dataset.unlink as ProviderId)} disconnected`)
      }),
    ),
  )
}

// ---- Admin > Settings

export const providerParts = (s: Settings) =>
  part(
    'Google and GitHub',
    html`${all.map(([id, name]) => row(name, s.providers[id] ? 'On' : 'Not set up', html`<button class="btn" id="${id}">${s.providers[id] ? 'Change' : 'Set up'}</button>`))}`,
    'People connect their account in Account > Security, then sign in with it.',
  )
export const wireProviders = (view: HTMLElement, s: Settings) =>
  all.forEach(([id]) => {
    const b = $<HTMLButtonElement>('#' + id, view)
    b.onclick = () =>
      attempt(b, async () => {
        await confirmed()
        setUp(id, s.providers[id])
      })
  })

const consoles = {
  google: ['https://console.cloud.google.com/auth/clients', 'Google Cloud console'],
  github: ['https://github.com/settings/developers', 'GitHub developer settings'],
}
function setUp(id: ProviderId, p?: Provider) {
  const [href, at] = consoles[id]
  const d = dialog(
    nameOf(id),
    html`<form novalidate>${err}<p>Create an OAuth ${id === 'google' ? 'client' : 'app'} in the <a class="link" href="${href}" target="_blank" rel="noopener">${at}</a>.</p>
    ${copyable(id === 'google' ? 'Authorized redirect URI' : 'Authorization callback URL', `${state.publicURL}/signin/${id}`)}
    <label class="f">Client ID<input class="in" name="clientId" value="${p?.clientId}" maxlength="255" autocapitalize="none" spellcheck="false" autocomplete="off" required></label>
    <label class="f">Client secret<input class="in" name="secret" type="password" maxlength="255" autocomplete="new-password" placeholder="${p ? 'Not changed' : ''}"></label>
    ${foot(html`${p && html`<button type="button" class="btn danger left" id="rm">Remove</button>`}<button class="btn pri">Save</button>`)}</form>`,
  )
  wireCopy(d)
  const done = async (text: string) => {
    await load()
    await draw()
    toast(text)
  }
  twice(maybe('#rm', d), 'Confirm remove', b =>
    attempt(
      b,
      async () => {
        await api('DELETE', '/api/settings/providers/' + id)
        await done('Removed')
      },
      $('.err', d),
    ),
  )
  onSubmit($<HTMLFormElement>('form', d), async f => {
    await api('PUT', '/api/settings/providers/' + id, { clientId: input(f, 'clientId').value, secret: input(f, 'secret').value })
    await done('Saved')
  })
}
