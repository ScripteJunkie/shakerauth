import { api } from './api'
import { appMark, arrive, backupField, codeField, form, gate, onPassword, onSubmit, passwordFields, press, signIn } from './gate'
import { handOver } from './leave'
import { load } from './router'
import type { Proof, SignedIn } from './types'
import { $, Html, err, html, input } from './ui'

// Signing in with something that was sent: links by email, and codes by email or text.

const back = html`<p class="alt"><button type="button" class="link" id="back">Back to sign in</button></p>`

/** Asks for a link. The answer never says whether an account exists. */
export function askForLink(kind: 'forgot' | 'email', typed: string, forApp: string | null) {
  const reset = kind === 'forgot'
  gate(
    html`<form><h1>${reset ? 'Reset your password' : 'Get a sign-in link'}</h1><p class="lead">${reset ? "We'll send you a link to choose a new one." : "We'll email you a link to sign in."}</p>${err}
    <label class="f">Username or email<input class="in" name="username" value="${typed}" autocomplete="username" autocapitalize="none" spellcheck="false" maxlength="254" required></label>
    <button class="btn pri">Send link</button>${back}</form>`,
  )
  press('#back', signIn)
  $('[name=username]').focus()
  onSubmit(form(), async f => {
    await api('POST', '/api/login/' + kind, { username: input(f, 'username').value, for: forApp ?? '' })
    gate(
      html`<h1>${reset ? 'Check your messages' : 'Check your email'}</h1><p class="lead">If the account has a verified ${reset ? 'email or phone' : 'email'}, a link is on its way.</p><button class="btn" id="back">Back to sign in</button>`,
    )
    press('#back', signIn)
  })
}

/** Where a sent link leads. Opening it does nothing yet, because mail scanners open links too. */
export function linkPage() {
  const token = location.hash.slice(1),
    forApp = new URLSearchParams(location.search).get('for'),
    reset = location.pathname === '/reset'
  // Out of the address bar's way, so nothing after this goes back to a used link.
  const leave = () => history.replaceState(null, '', forApp ? '/signin?for=' + encodeURIComponent(forApp) : '/')
  gate(
    html`<form><h1>${reset ? 'Reset your password' : 'Sign in to ShakerAuth'}</h1>${reset && html`<p class="lead">You'll be signed out on all other devices.</p>`}${err}<button class="btn pri">${reset ? 'Continue' : 'Sign in'}</button>${back}</form>`,
  )
  press('#back', () => {
    leave()
    return signIn()
  })
  const done = async (r: SignedIn) => {
    leave()
    if (!r.reset) return arrive()
    handOver()
    await load()
    newPassword()
  }
  onSubmit(form(), async () => {
    const r = await api<SignedIn>('POST', '/api/login/link', { token })
    if (r.code) {
      leave()
      return secondStep(r.methods ?? [], done)
    }
    return done(r)
  })
}

function newPassword() {
  gate(html`<form><h1>Choose a new password</h1>${err}${passwordFields()}<button class="btn pri">Save</button></form>`)
  $('[name=password]').focus()
  onPassword(form(), arrive)
}

const by = { app: 'Use your authenticator app', email: 'Use a code by email', phone: 'Use a code by text', backup: 'Use a backup code' }

/** The second step after signing in elsewhere, on a page that hasn't loaded what it's for yet. */
export async function signedInBy(r: SignedIn) {
  secondStep(r.methods ?? [], arrive, await appMark())
}

/** The second step, with a choice when there's more than one. */
export function secondStep(methods: Proof[], done: (r: SignedIn) => unknown, top?: Html, now = methods[0], sent = false) {
  if (!now) return signIn()
  const backup = now.method === 'backup',
    app = now.method === 'app' || backup, // nothing has to be sent
    others = methods.filter(m => m !== now)
  gate(
    html`<form><h1>Two-factor authentication</h1><p class="lead">${backup ? 'Enter one of your backup codes.' : app ? 'Enter the code from your authenticator app.' : sent ? `Enter the code we sent to ${now.to}.` : `We'll send a code to ${now.to}.`}</p>${err}
    ${app || sent ? html`${backup ? backupField : codeField}<button class="btn pri">Verify</button>` : html`<button class="btn pri">Send code</button>`}
    ${sent && html`<p class="alt"><button type="button" class="link" id="again">Send a new code</button></p>`}
    ${others.map(m => html`<p class="alt"><button type="button" class="link" id="by-${m.method}">${by[m.method]}</button></p>`)}
    <p class="alt"><button type="button" class="link" id="back">Back</button></p></form>`,
    top,
  )
  const send = async () => {
    await api('POST', '/api/login/code/send', { method: now.method })
    secondStep(methods, done, top, now, true)
  }
  press('#back', signIn)
  press('#again', send)
  for (const m of others) press('#by-' + m.method, () => secondStep(methods, done, top, m))
  if (!app && !sent) return onSubmit(form(), send)
  $('[name=code]').focus()
  onSubmit(form(), async f => done(await api<SignedIn>('POST', '/api/login/code', { code: input(f, 'code').value, method: now.method })))
}
