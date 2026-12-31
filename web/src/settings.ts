import { api, attempt } from './api'
import { row, toggle } from './dialog'
import { part } from './parts'
import { draw, load } from './router'
import { sendingParts, wireSending } from './sending'
import { providerParts, wireProviders } from './social'
import { state } from './state'
import type { Settings } from './types'
import { $$, html, put, toast } from './ui'

export async function settings(view: HTMLElement) {
  const s = await api<Settings>('GET', '/api/settings'),
    any = !!(s.mail || s.texts)
  put(
    view,
    html`<header class="head"><h1>Settings</h1></header><div class="stack">
    ${part(
      'Sign-in',
      html`${toggle('requireCode', s.requireCode, 'Require two-factor authentication', "For everyone with a password. Passkeys don't need it.")}
      ${toggle('messageCodes', s.messageCodes, 'Two-factor codes by email and text', any ? 'Less secure than an authenticator app. If disabled, people who rely on them sign in with just a password.' : 'Set up email or text messages first', !any)}
      ${toggle('emailLinks', s.emailLinks, 'Email sign-in links', s.mail ? 'Sign in with a link instead of a password' : 'Set up email first', !s.mail)}
      ${toggle('rememberUsername', s.rememberUsername, 'Remember last username', 'Fills it in on the sign-in page of the same browser')}`,
    )}
    ${providerParts(s)}
    ${sendingParts(s)}
    ${part('Server', html`${row('Address', state.publicURL)}${row('Version', state.version)}${row('Source code', html`<a class="link" href="https://github.com/ScripteJunkie/shakerauth" target="_blank" rel="noopener">github.com/ScripteJunkie/shakerauth</a>`)}`)}</div>`,
  )
  wireProviders(view, s)
  wireSending(view, s)
  $$<HTMLInputElement>('.switch', view).forEach(i => {
    i.id = i.name // focus comes back to it after a redraw
    i.onchange = () => {
      const on = i.checked
      void attempt(i, async () => {
        try {
          await api('PUT', '/api/settings', { [i.name]: on })
        } catch (e) {
          i.checked = !on
          throw e
        }
        await load()
        await draw()
        toast(i.name !== 'requireCode' ? 'Saved' : on ? 'Two-factor authentication is now required' : 'Two-factor authentication is now optional')
      })
    }
  })
}
