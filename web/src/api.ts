import { signInAgain } from './again'
import { signIn } from './gate'
import { state } from './state'
import { maybe, toast } from './ui'

export class Failure extends Error {
  constructor(
    message: string,
    readonly status = 0,
    readonly reauth = false,
  ) {
    super(message)
  }
}

/** They chose not to confirm who they are. Nothing went wrong, so nothing is said. */
export class Canceled extends Error {}

type Method = 'GET' | 'POST' | 'PUT' | 'DELETE'

/** Asks the server. If that needs them to sign in again, they do it on this page, and then it's asked again. */
export async function api<T = unknown>(method: Method, url: string, body?: unknown, type?: string): Promise<T> {
  for (let tries = 0; ; tries++)
    try {
      return await send<T>(method, url, body, type)
    } catch (e) {
      const again = e instanceof Failure && e.reauth && (e.status === 401 || e.status === 403)
      if (!again || !state.me || tries > 2) throw e
      await signInAgain(e.status === 401)
    }
}
async function send<T>(method: Method, url: string, body?: unknown, type = 'application/json'): Promise<T> {
  let r: Response
  try {
    r = await fetch(url, {
      method,
      headers: body === undefined ? {} : { 'Content-Type': type },
      // So a change made just before leaving still gets there. Browsers only allow it for small ones.
      keepalive: method === 'PUT' && JSON.stringify(body ?? '').length < 20000,
      body: body === undefined ? undefined : body instanceof Blob ? body : JSON.stringify(body),
    })
  } catch {
    throw new Failure("Can't reach ShakerAuth. Check your connection, then try again.")
  }
  const d = await r.json().catch(() => ({ error: `Unexpected response from the server (${r.status}).` }))
  if (r.ok) return d
  throw new Failure(d.error, r.status, d.reauth)
}

export const said = (e: unknown) => (e instanceof Error ? e.message : String(e))

/** Runs a form or button action: disables it while busy, and shows any error beside it. */
export async function attempt(button: HTMLButtonElement | HTMLInputElement | null, fn: () => unknown, place?: HTMLElement | null) {
  if (button) button.disabled = true
  if (place) place.hidden = true
  try {
    await fn()
  } catch (e) {
    if (e instanceof Canceled) return
    if (e instanceof Failure && e.reauth) return startOver(e)
    if (place?.isConnected) {
      place.textContent = said(e)
      place.hidden = false
    } else toast(said(e))
  } finally {
    if (button) button.disabled = false
  }
}

/** A sign-in that ran out of time goes back to its first step, which says why. */
function startOver(e: Failure) {
  signIn()
  const place = maybe('#gate .err')
  if (!place) return
  place.textContent = e.message
  place.hidden = false
}
