import { signedInAgain } from './again'
import { api, attempt } from './api'
import { face } from './icons'
import { askForLink, secondStep } from './links'
import { codeList, wireCodeList } from './backup'
import { nameFields } from './parts'
import { socialButtons, wireSocial } from './social'
import { addPasskey, canKeepPasskey, passkeysWork, stopWaiting, suggestPasskeys, usePasskey } from './passkey'
import { signOutHere, tellTabs } from './leave'
import { look } from './look'
import { scroller } from './pin'
import { draw, isPage, load, show } from './router'
import { closeWindow, signOut } from './shell'
import { state, user } from './state'
import type { Backup, Badge, NewCode, SignedIn } from './types'
import { $, Html, err, html, ic, input, maybe, put, raw } from './ui'

// Everything someone sees before they are fully signed in.

const mark = html`<img class="mark" src="/logo.svg" alt="ShakerAuth">`

/** Every step starts at the top, wherever the last one was scrolled to. */
export function toTop() {
  scroller().scrollTop = 0
}
export const gate = (inner: Html, top: Html = mark) => {
  stopWaiting()
  if (state.again) return put($('#reauth'), html`<div id="gate"><div class="card glass">${top}${inner}</div></div>`)
  closeWindow()
  put($('#root'), html`<main id="gate"><div class="card glass">${top}${inner}</div></main>`)
  toTop()
}

/** What the page's form does. Errors show above its fields. */
export const onSubmit = (form: HTMLFormElement, fn: (form: HTMLFormElement) => unknown) => {
  form.onsubmit = e => {
    e.preventDefault()
    void attempt($<HTMLButtonElement>('.btn:not([type=button])', form), () => fn(form), $('.err', form))
  }
}
// An address typed without http:// or https:// gets https://, before the browser checks it.
addEventListener(
  'change',
  e => {
    const el = e.target,
      v = el instanceof HTMLInputElement && el.type === 'url' ? el.value.trim() : ''
    if (v && !/^[a-z][a-z0-9+.-]*:\/\//i.test(v)) (el as HTMLInputElement).value = 'https://' + v.replace(/^\/+/, '')
  },
  true,
)
export const form = () => $<HTMLFormElement>('#gate form')
/** What a button outside a form does, if the button is there. */
export const press = (id: string, fn: () => unknown) => {
  const b = maybe<HTMLButtonElement>(id)
  if (b) b.onclick = () => attempt(b, fn, maybe('#gate .err'))
}

export function wrongAddress() {
  gate(
    html`<h1>Wrong address</h1><p class="lead">ShakerAuth only works at ${state.publicURL}. If that address doesn't open yet, point your reverse proxy at this server.</p><a class="btn pri" href="${state.publicURL}">Open ShakerAuth</a>`,
  )
}

export async function arrive() {
  stopWaiting()
  tellTabs()
  if (state.again) return signedInAgain()
  const id = waitingFor()
  if (id) {
    location.replace('/signin/resume?for=' + encodeURIComponent(id))
    // Most apps answer at once. For the others, say what's happening.
    setTimeout(
      () =>
        gate(
          html`<h1 role="status">${forApp ? `Opening ${forApp.name}` : 'Signing in'}</h1><div class="spinner" aria-hidden="true"></div>`,
          forApp ? face(forApp) : mark,
        ),
      300,
    )
    return new Promise<never>(() => {}) // the button stays off until the page is gone
  }
  const page = isPage(location.pathname) && !state.setupNeeded
  await load('/')
  const { me } = state
  if (!page && me?.enrolled && !me.needsCode && !me.passkey && !me.prefs.asked && (await canKeepPasskey())) {
    // Noted before it's shown, so closing the page counts as an answer too.
    await api('POST', '/api/account/passkeys/offered')
    look.asked = true
    return offer()
  }
  state.arriving = !page
  await show(page ? location.pathname : '/') // back to the page that asked them to sign in again
}

/** Shown once. It can be added later in the account's settings. */
function offer() {
  gate(html`<h1>Add a passkey?</h1><p class="lead">Use your fingerprint, face or device PIN instead of your password.</p>${err}
    <button class="btn pri" id="pk">${ic('key')}Add passkey</button><button class="btn" id="skip">Not now</button>
    ${!user().code && html`<p class="alt"><button class="link" id="go">Set up two-factor authentication</button></p>`}`)
  press('#pk', async () => {
    await addPasskey()
    await arrive()
  })
  press('#skip', arrive)
  press('#go', () => scanCode(offer, arrive))
}

// An app sent this person here to sign in, and gets them back afterwards.
export const waitingFor = () => (location.pathname === '/signin' ? new URLSearchParams(location.search).get('for') : null)
let forApp: Badge | null = null
export async function signInFor(id: string) {
  try {
    forApp = await api<Badge>('GET', '/api/waiting/' + encodeURIComponent(id))
  } catch {
    return problemPage('expired')
  }
  signIn()
}

/** The icon over the card: the app they're signing in to, or ours. */
export async function appMark() {
  const id = waitingFor()
  if (!id) return mark
  forApp = await api<Badge>('GET', '/api/waiting/' + encodeURIComponent(id)).catch(() => null)
  return forApp ? face(forApp) : mark
}

export function problemPage(why: string) {
  const known: Record<string, [string, string]> = {
    access: ["You don't have access to this app", 'Ask an admin for access.'],
    client: ['Unknown app', 'The client ID or entity ID is wrong, or single sign-on is turned off for this app.'],
    email: ['You need an email address', 'This app knows people by email. Add yours to your profile, or ask an admin.'],
    redirect: ['Redirect URL not allowed', "An admin can add it in the app's single sign-on settings. It must match exactly, including the port."],
    expired: ['Sign-in timed out', 'Go back to the app and try again.'],
    busy: ['Too many sign-ins', 'Wait five minutes, then go back to the app and try again.'],
    request: ['Invalid sign-in request', 'Go back to the app and try again.'],
  }
  const [title, text] = known[why] ?? ["Sign-in didn't work", 'Go back to the app and try again. Details are in the server log.']
  gate(html`<h1>${title}</h1><p class="lead">${text}</p><a class="btn pri" href="/">Back to apps</a>`)
}

export function signIn() {
  const app = waitingFor() ? forApp : null,
    { me, last } = state,
    confirming = state.again === 'confirm',
    expired = state.again === 'expired',
    whose = me?.username || state.renew
  const title = html`<h1>${confirming ? "Confirm it's you" : app ? `Sign in to ${app.name}` : 'Sign in'}</h1>${expired && html`<p class="lead">Your session expired.</p>`}`
  const top = confirming ? html`` : app ? face(app) : mark
  // Someone confirming who they are might only have a passkey.
  const password = !confirming || me?.password,
    passkey = !confirming || me?.passkey,
    // The quickest way in goes first where it's known to work.
    first = password && passkey && state.passkeyHere
  const byKey = html`<button type="button" class="btn ${(first || !password) && 'pri'}" id="pk">${ic('key')}${confirming ? 'Use a passkey' : 'Sign in with a passkey'}</button>`
  gate(
    html`<form>${title}${err}${first && html`${byKey}<p class="or"><span>or</span></p>`}
    ${
      password &&
      html`${confirming ? html`<input type="text" name="username" value="${whose}" autocomplete="username" hidden>` : html`<label class="f">Username<input class="in" name="username" value="${whose || last}" autocomplete="username webauthn" autocapitalize="none" spellcheck="false" required ${whose && raw('readonly')}></label>`}
    <label class="f">Password<input class="in" name="password" type="password" autocomplete="current-password" required></label>
    <button class="btn ${!first && 'pri'}">${confirming ? 'Continue' : 'Sign in'}</button>`
    }
    ${passkey && !first && byKey}
    ${!confirming && state.emailLinks && html`<button type="button" class="btn" id="mail">${ic('mail')}Email me a sign-in link</button>`}
    ${!confirming && socialButtons()}
    ${!confirming && state.canReset && html`<p class="alt"><button type="button" class="link" id="forgot">Forgot password?</button></p>`}
    ${confirming && html`<p class="alt"><button type="button" class="link" id="cancel">Cancel</button></p>`}
    ${whose && !confirming && html`<p class="alt"><button type="button" class="link" id="other">Use another account</button></p>`}</form>`,
    top,
  )
  press('#cancel', () => $<HTMLDialogElement>('#reauth').close())
  press('#other', () => signOutHere(true))
  wireSocial($('#gate .err'))
  press('#forgot', () => askForLink('forgot', input(form(), 'username').value, waitingFor()))
  press('#mail', () => askForLink('email', input(form(), 'username').value, waitingFor()))
  press('#pk', async () => {
    await usePasskey()
    await arrive()
  })
  if (!confirming)
    void suggestPasskeys(finish =>
      attempt(
        maybe<HTMLButtonElement>('#pk'),
        async () => {
          await finish()
          await arrive()
        },
        maybe('#gate .err'),
      ),
    )
  if (!password) return
  onSubmit(form(), async f => {
    const r = await api<SignedIn>('POST', '/api/login/password', { username: input(f, 'username').value, password: input(f, 'password').value })
    if (r.code) secondStep(r.methods ?? [], arrive, top)
    else await arrive()
  })
  if (first) $('#pk').focus()
  else $(whose || last ? '[name=password]' : '[name=username]').focus()
}

export const codeField = html`<label class="f">6-digit code<input class="in" name="code" inputmode="numeric" autocomplete="one-time-code" maxlength="7" required></label>`
export const backupField = html`<label class="f">Backup code<input class="in" name="code" autocomplete="off" autocapitalize="characters" spellcheck="false" maxlength="20" required></label>`

export function setupPage() {
  gate(html`<form><h1>Create your admin account</h1><p class="lead">The setup code is in the server log.</p>${err}
    <label class="f">Setup code<input class="in" name="code" autocomplete="off" autocapitalize="characters" spellcheck="false" required></label>
    ${nameFields(undefined, true)}
    <label class="f">Username<input class="in" name="username" autocomplete="username" autocapitalize="none" spellcheck="false" maxlength="32" required></label>
    <button class="btn pri">Continue</button></form>`)
  onSubmit(form(), async f => {
    await api('POST', '/api/setup', Object.fromEntries(new FormData(f)))
    tellTabs()
    await load()
    await show('/')
  })
}

export function recoverPage() {
  const token = location.hash.slice(1),
    join = location.pathname === '/join'
  gate(
    join
      ? html`<form><h1>You've been invited</h1><p class="lead">Set up your account to get started.</p>${err}<button class="btn pri">Get started</button></form>`
      : html`<form><h1>Recover your account</h1><p class="lead">You'll be signed out on all other devices.</p>${err}<button class="btn pri">Continue</button></form>`,
  )
  onSubmit(form(), async () => {
    await api('POST', '/api/recover', { token })
    tellTabs()
    await load(join ? '/' : '/account/security')
    history.replaceState(null, '', join ? '/' : '/account/security')
    await draw()
  })
}

// The account can't be used until it has a password or a passkey.
export function enroll() {
  gate(html`<form><h1>Create a password</h1>${err}${passwordFields()}<button class="btn pri">Continue</button>
    ${passkeysWork() && html`<p class="alt"><button type="button" class="link" id="pk">Use a passkey instead</button></p>`}</form>`)
  $('[name=password]').focus()
  press('#pk', async () => {
    await addPasskey()
    await arrive()
  })
  onPassword(form(), arrive)
}

// Shown when an admin requires a second step and there isn't one yet.
export function codeStep() {
  gate(html`<h1>Two-factor authentication</h1><p class="lead">It's required for your account. You'll need an authenticator app.</p>${err}
    <button class="btn pri" id="go">Continue</button>${user().passkey && html`<button class="btn" id="drop">Remove password and use passkey</button>`}
    <p class="alt"><button class="link" id="leave">Sign out</button></p>`)
  $('#leave').onclick = signOut
  press('#go', () => scanCode(codeStep, arrive))
  press('#drop', async () => {
    await api('DELETE', '/api/account/password')
    await arrive()
  })
}

async function scanCode(back: () => void, done: () => unknown) {
  const o = await api<NewCode>('POST', '/api/account/code/begin')
  gate(
    html`<form><h1>Two-factor authentication</h1>${codeSetup(o)}<button class="btn pri">Verify</button><p class="alt"><button type="button" class="link" id="back">Back</button></p></form>`,
  )
  press('#back', back)
  onCode(form(), codes => {
    if (!codes) return done()
    gate(html`<h1>Backup codes</h1>${codeList(codes)}${err}<button class="btn pri" id="ok">Continue</button>`)
    wireCodeList($('#gate'), codes)
    press('#ok', done)
  })
}

export const passwordFields = () => html`<input type="text" name="username" value="${user().username}" autocomplete="username" hidden>
  <label class="f">Password<input class="in" name="password" type="password" autocomplete="new-password" minlength="12" required><small class="mut">At least 12 characters</small></label>
  <label class="f">Confirm password<input class="in" name="again" type="password" autocomplete="new-password" required></label>`
export const codeSetup = (o: NewCode) =>
  html`<p class="lead">Scan the QR code with your authenticator app.</p>${err}<div class="qr"><img src="${o.qr}" alt="QR code"><div><small class="mut">Or enter this key</small><br><code>${(o.secret.match(/.{1,4}/g) ?? []).join(' ')}</code></div></div>${codeField}`
export const onPassword = (form: HTMLFormElement, done: () => unknown) =>
  onSubmit(form, async () => {
    const password = input(form, 'password'),
      again = input(form, 'again')
    if (password.value !== again.value) {
      again.value = ''
      again.focus()
      throw new Error("Passwords don't match.")
    }
    await api('PUT', '/api/account/password', { password: password.value })
    await done()
  })
/** `done` gets the backup codes that were made along with it, unless they had some. */
export const onCode = (form: HTMLFormElement, done: (codes?: string[]) => unknown) =>
  onSubmit(form, async () => {
    const { backup } = await api<Backup>('POST', '/api/account/code/finish', { code: input(form, 'code').value })
    await done(backup)
  })
