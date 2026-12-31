import type { App, Me } from './types'

/** Everything the pages share. */
export const state = {
  me: null as Me | null,
  /** Whose session expired in this browser, so only a password is needed. */
  renew: '',
  setupNeeded: false,
  canReset: false,
  emailLinks: false,
  /** Google and GitHub, when they're set up. */
  providers: [] as string[],
  /** The username to start with on the sign-in page. */
  last: '',
  /** This device has a passkey that works here. */
  passkeyHere: false,
  publicURL: '',
  version: '',
  icons: [] as string[],
  apps: [] as App[],
  /** Play the wallpaper animation on the next launcher draw. */
  arriving: false,
  /** Signing in again over the page: to confirm who they are, or because their session expired. */
  again: '' as '' | 'confirm' | 'expired',
}

/** For pages that only ever show to someone who is signed in. */
export const user = (): Me => {
  if (!state.me) throw new Error('Sign in to continue.')
  return state.me
}
