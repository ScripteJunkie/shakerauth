import { api } from './api'
import { device } from './ui'

// The browser wants bytes, and JSON has base64url.
const bytes = (s: string) => Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/')), c => c.charCodeAt(0))
const b64 = (b: ArrayBuffer) =>
  btoa(String.fromCharCode(...new Uint8Array(b)))
    .replace(/\+/g, '-')
    .replace(/\//g, '_')
    .replace(/=/g, '')

interface Descriptor {
  id: string
  type: 'public-key'
  transports?: AuthenticatorTransport[]
}
interface CreateJSON {
  publicKey: Omit<PublicKeyCredentialCreationOptions, 'challenge' | 'user' | 'excludeCredentials'> & {
    challenge: string
    user: { id: string; name: string; displayName: string }
    excludeCredentials?: Descriptor[]
  }
}
interface GetJSON {
  publicKey: Omit<PublicKeyCredentialRequestOptions, 'challenge' | 'allowCredentials'> & { challenge: string; allowCredentials?: Descriptor[] }
}

const list = (l: Descriptor[] = []) => l.map(c => ({ ...c, id: bytes(c.id) }))

export const passkeysWork = () => !!window.PublicKeyCredential

async function ask(run: () => Promise<Credential | null>) {
  if (!passkeysWork()) throw new Error("This browser doesn't support passkeys.")
  try {
    return (await run()) as PublicKeyCredential
  } catch (e) {
    const name = e instanceof Error ? e.name : ''
    if (name === 'InvalidStateError') throw new Error('This device already has a passkey for your account.')
    if (name === 'NotAllowedError') throw new Error('Passkey canceled or timed out. Try again.')
    throw new Error(`Your browser couldn't use a passkey: ${e instanceof Error ? e.message : e}`)
  }
}
const envelope = (c: PublicKeyCredential, response: object) => ({
  id: c.id,
  rawId: b64(c.rawId),
  type: c.type,
  authenticatorAttachment: c.authenticatorAttachment,
  clientExtensionResults: c.getClientExtensionResults(),
  response,
})

/** Tells the server when the passkey is on this device, not on a phone or key that was used with it. */
const here = (c: PublicKeyCredential, sep = '?') => (c.authenticatorAttachment === 'platform' ? sep + 'here' : '')

export async function addPasskey() {
  const { publicKey: o } = await api<CreateJSON>('POST', '/api/account/passkeys/begin')
  const c = await ask(() =>
    navigator.credentials.create({
      publicKey: { ...o, challenge: bytes(o.challenge), user: { ...o.user, id: bytes(o.user.id) }, excludeCredentials: list(o.excludeCredentials) },
    }),
  )
  const r = c.response as AuthenticatorAttestationResponse
  await api(
    'POST',
    '/api/account/passkeys/finish?name=' + encodeURIComponent(device(navigator.userAgent)) + here(c, '&'),
    envelope(c, { clientDataJSON: b64(r.clientDataJSON), attestationObject: b64(r.attestationObject), transports: r.getTransports?.() ?? [] }),
  )
}

/** Whether this device can keep a passkey itself, with a fingerprint, face or PIN. */
export const canKeepPasskey = async () =>
  passkeysWork() && (await PublicKeyCredential.isUserVerifyingPlatformAuthenticatorAvailable?.().catch(() => false)) === true

const get = (o: GetJSON['publicKey'], more?: CredentialRequestOptions) =>
  navigator.credentials.get({ ...more, publicKey: { ...o, challenge: bytes(o.challenge), allowCredentials: list(o.allowCredentials) } })
async function finish(c: PublicKeyCredential) {
  const r = c.response as AuthenticatorAssertionResponse
  await api(
    'POST',
    '/api/login/passkey/finish' + here(c),
    envelope(c, {
      clientDataJSON: b64(r.clientDataJSON),
      authenticatorData: b64(r.authenticatorData),
      signature: b64(r.signature),
      userHandle: r.userHandle ? b64(r.userHandle) : undefined,
    }),
  )
}
export async function usePasskey() {
  stopWaiting()
  const { publicKey: o } = await api<GetJSON>('POST', '/api/login/passkey/begin')
  await finish(await ask(() => get(o)))
}

let waiting: AbortController | undefined
export const stopWaiting = () => {
  waiting?.abort()
  waiting = undefined
}
/** Has the browser list this device's passkeys with its suggestions for the username. It shows nothing when there are none. */
export async function suggestPasskeys(done: (finish: () => Promise<void>) => unknown) {
  stopWaiting()
  if (!passkeysWork() || !(await PublicKeyCredential.isConditionalMediationAvailable?.().catch(() => false))) return
  const mine = (waiting = new AbortController())
  // A step lasts five minutes, so there's a new one before that.
  const again = setTimeout(() => {
    const start = () => mine === waiting && void suggestPasskeys(done)
    if (document.hidden) document.addEventListener('visibilitychange', start, { once: true })
    else start()
  }, 270000)
  mine.signal.addEventListener('abort', () => clearTimeout(again))
  try {
    const { publicKey: o } = await api<GetJSON>('POST', '/api/login/passkey/begin?waiting')
    if (mine !== waiting) return
    const c = await get(o, { mediation: 'conditional', signal: mine.signal })
    if (mine !== waiting || !c) return
    done(() => finish(c as PublicKeyCredential))
  } catch {
    /* nobody asked for it, and the button still works */
  }
}
