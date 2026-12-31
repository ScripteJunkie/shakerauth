import { api, attempt } from './api'
import { appBody, appFields, categoriesOf } from './apps'
import { dialog, foot } from './dialog'
import { onSubmit } from './gate'
import { iconsOr, wireIcon } from './iconfield'
import { saveSlots, slots } from './layout'
import { loadApps } from './router'
import { state } from './state'
import { suggest } from './suggest'
import type { App } from './types'
import { $, colors, err, html, input, maybe, toast } from './ui'

// Links people add for themselves. Nobody else sees them.

/** Adds a link, or changes one. */
export const editLink = (app: App | null, done: () => unknown) =>
  iconsOr(() => {
    const a = app ? { ...app, color: app.color || colors[0]! } : { name: '', url: '', category: '', icon: 'glyph:app-window', color: colors[0]! }
    const d = dialog(
      app ? 'Edit link' : 'Add link',
      html`<form>${err}${appFields(a)}${foot(html`${app && html`<button type="button" class="btn left" id="rm">Delete</button>`}<button class="btn pri">${app ? 'Save' : 'Add link'}</button>`)}</form>`,
    )
    const form = $<HTMLFormElement>('form', d),
      name = input(form, 'name'),
      ready = wireIcon(form, a, !app, name)
    suggest(input(form, 'category'), categoriesOf(state.apps))
    name.focus()
    const rm = maybe<HTMLButtonElement>('#rm', d)
    if (app && rm)
      rm.onclick = () =>
        attempt(rm, async () => {
          await removeLink(app, done)
          d.close()
        })
    onSubmit(form, async () => {
      await ready()
      const made = await api<App>(app ? 'PUT' : 'POST', '/api/account/apps' + (app ? '/' + app.id : ''), appBody(form, a))
      await loadApps()
      d.close()
      done()
      if (!app) $(`[data-app="${made.id}"]`).scrollIntoView({ block: 'nearest', behavior: 'smooth' })
    })
  })

export async function removeLink(app: App, done: () => unknown) {
  const was = slots()
  await api('DELETE', '/api/account/apps/' + app.id)
  await loadApps()
  done()
  toast(`${app.name} deleted`, () =>
    attempt(null, async () => {
      const { name, url, category, icon, color } = app,
        again = await api<App>('POST', '/api/account/apps', { name, url, category, icon, color })
      await loadApps()
      // Back where it was, unless things have moved since.
      if (was.flatMap(s => s.apps).length === state.apps.length) saveSlots(was.map(s => ({ ...s, apps: s.apps.map(id => (id === app.id ? again.id : id)) })))
      if (maybe('#home')) done()
    }),
  )
}
