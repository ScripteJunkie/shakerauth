import { signedInAgain, signInAgain } from './again'
import { api } from './api'
import { state } from './state'
import type { State } from './types'

// Leaving nothing behind: signing out clears this browser, and every open tab goes with it.

const tabs = 'BroadcastChannel' in window ? new BroadcastChannel('shakerauth') : null

/** Loads the page again, so nothing of the last person is left in memory, on the page or in storage. */
function wipe(to: string) {
  try {
    localStorage.clear()
    sessionStorage.clear()
  } catch {
    /* storage is optional */
  }
  document.documentElement.classList.add('leaving')
  location.replace(to)
  return new Promise<never>(() => {}) // nothing else may draw here
}
// An app that's waiting for them to sign in still is.
const start = () => (location.pathname === '/signin' ? location.href : '/')

/** `forget` also drops the username, for when someone else is about to sign in. */
export async function signOutHere(forget = false) {
  await api('POST', '/api/logout' + (forget ? '?forget' : ''))
  tabs?.postMessage('changed')
  return wipe(start())
}
/** After someone signs in, for the other tabs. */
export const tellTabs = () => tabs?.postMessage('changed')

/** Who this page has been showing things for, and whether they were signed in. */
let shown = '',
  last = ''
const status = (s: State) => (s.user ? 'in ' + s.user.username : s.renew ? 'expired ' + s.renew.username : '')
/** Starts again if the page was showing someone else's things, or theirs after they signed out. */
export async function settle(s: State, to = start()) {
  const now = s.user?.username ?? s.renew?.username ?? ''
  if (shown && shown !== now) await wipe(to)
  shown = now
  last = status(s)
}

/** Lets someone else carry on without starting again, for a page that has only shown a sign-in step. */
export const handOver = () => {
  shown = ''
}

/** Checks that whoever this page is for is still signed in. */
let checked = Date.now(),
  checking = false
export async function check() {
  if (checking) return
  checking = true
  checked = Date.now()
  try {
    const s = await api<State>('GET', '/api/state')
    // Signed out, expired, someone else, or signed in from another tab.
    if (status(s) !== last) {
      await settle(s)
      // Whatever they were doing is still there after they sign in.
      if (state.again && s.user) await signedInAgain()
      else if (state.me && !s.user) void signInAgain(true).catch(() => {})
      else location.reload()
    }
  } catch {
    /* no connection: the next one will do */
  } finally {
    checking = false
  }
}
if (tabs) tabs.onmessage = () => void check()
// Going back can bring a page back as it was left.
addEventListener('pageshow', e => {
  if (!e.persisted) return
  if (state.me) document.documentElement.classList.add('leaving')
  void check().finally(() => document.documentElement.classList.remove('leaving'))
})
// Coming back to the page finds out before they start on something.
const back = () => {
  if (!document.hidden && state.me && Date.now() - checked > 60000) void check()
}
document.addEventListener('visibilitychange', back)
addEventListener('focus', back)
