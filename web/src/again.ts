import { api, Canceled, Failure } from './api'
import { signIn } from './gate'
import { settle } from './leave'
import { stopWaiting } from './passkey'
import { state } from './state'
import type { State } from './types'
import { $, maybe, put } from './ui'

// Signing in again without leaving the page, so nothing typed on it is lost. Either their session expired,
// or a sensitive change needs them to confirm who they are.

const box = () => $<HTMLDialogElement>('#reauth')
let asking: Promise<void> | undefined
let end: ((done: boolean) => void) | undefined

/** Resolves once they've signed in. Everything that needs it waits for the same dialog. */
export const signInAgain = (expired: boolean) =>
  (asking ??= ask(expired).finally(() => {
    asking = undefined
  }))

async function ask(expired: boolean) {
  if (expired) {
    const s = await api<State>('GET', '/api/state')
    await settle(s) // starts again if they were signed out, instead of only running out of time
    if (s.user) return // another tab did it already
    if (maybe('#root #gate')) {
      location.reload()
      return new Promise<never>(() => {})
    }
    state.passkeyHere = !!s.passkeyHere
  }
  state.again = expired ? 'expired' : 'confirm'
  // What was on the page stays, but nobody else should read it.
  document.documentElement.classList.toggle('locked', expired)
  const d = box()
  d.showModal()
  signIn()
  try {
    await new Promise<void>((yes, no) => {
      end = done => (done ? yes() : no(new Canceled()))
      d.oncancel = e => expired && e.preventDefault()
      // Browsers let a second Escape through.
      d.onclose = () => (expired ? d.showModal() : end?.(false))
      d.onclick = e => {
        if (!expired && (e.target as Element).id === 'gate') d.close()
      }
    })
  } finally {
    end = d.onclose = null!
    stopWaiting()
    state.again = ''
    document.documentElement.classList.remove('locked')
    d.close()
    put(d, '')
  }
}

/** After signing in, here or in another tab. If it's someone else, the page starts again as theirs. */
export async function signedInAgain() {
  const s = await api<State>('GET', '/api/state')
  await settle(s)
  if (!s.user) throw new Failure('Sign in to continue.')
  end?.(true)
}

/** Has them confirm who they are before a form that needs it, not after they've filled it in. */
export const confirmed = () => api('GET', '/api/account/fresh')
