import { devices, profile, security, preferences } from './account'
import { activity } from './activity'
import { api } from './api'
import { appearance } from './appearance'
import { appPage } from './app'
import { appList } from './apps'
import { codeStep, enroll, problemPage, recoverPage, setupPage, signIn, signInFor, waitingFor, wrongAddress } from './gate'
import { groupList, groupPage } from './groups'
import { launcher } from './launcher'
import { settle } from './leave'
import { linkPage } from './links'
import { paint, useLook } from './look'
import { peopleList } from './people'
import { personPage } from './person'
import { settings } from './settings'
import { closeWindow, shell } from './shell'
import { cameBack, finishSocial } from './social'
import { state } from './state'
import type { App, Can, State } from './types'
import { $$ } from './ui'

/** Draws into `view`. `id` and `tab` come from the address, such as /admin/apps/3/access. */
export type Page = (view: HTMLElement, id: number, tab: string) => Promise<void>

/** Pages in the window, and what someone must be able to do to see them. Everything else is on the wallpaper. */
const routes: [RegExp, keyof Can | null, Page][] = [
  [/^\/account$/, null, profile],
  [/^\/account\/preferences$/, null, preferences],
  [/^\/account\/appearance$/, null, appearance],
  [/^\/account\/security$/, null, security],
  [/^\/account\/devices$/, null, devices],
  [/^\/admin\/apps$/, 'apps', appList],
  [/^\/admin\/apps\/(\d+)(?:\/(access|sso|widget))?$/, 'apps', appPage],
  [/^\/admin\/people$/, 'people', peopleList],
  [/^\/admin\/people\/(\d+)(?:\/(access|security))?$/, 'people', personPage],
  [/^\/admin\/groups$/, 'people', groupList],
  [/^\/admin\/groups\/(\d+)(?:\/(apps|settings))?$/, 'people', groupPage],
  [/^\/admin\/activity$/, 'settings', activity],
  [/^\/admin\/settings$/, 'settings', settings],
]
export const isPage = (path: string) => routes.some(([at]) => at.test(path))

/** Asks who is signed in. If it's someone else than before, the page starts again at `to`. */
export async function load(to?: string) {
  const s = await api<State>('GET', '/api/state')
  await settle(s, to)
  state.setupNeeded = s.setup
  state.publicURL = s.url
  state.canReset = !!s.canReset
  state.emailLinks = !!s.emailLinks
  state.providers = s.providers ?? []
  state.last = s.last ?? ''
  state.passkeyHere = !!s.passkeyHere
  state.version = s.version ?? ''
  state.me = s.user ?? null
  state.icons = s.icons ?? []
  state.renew = s.renew?.username ?? ''
  if (!state.me) return useLook(s.renew?.prefs ?? {})
  useLook(state.me.prefs)
  if (state.me.enrolled && !state.me.needsCode) await loadApps()
}
export const loadApps = async () => {
  state.apps = await api<App[]>('GET', '/api/apps')
}

export function show(path: string) {
  if (path !== location.pathname) history.pushState(null, '', path)
  return draw()
}
addEventListener('popstate', () => {
  void draw()
})

/** Shuts any menu or dialog, for when the page underneath changes. */
export const closeAll = () => {
  $$('[popover]:popover-open:not(#toast)').forEach(p => p.hidePopover())
  $$<HTMLDialogElement>('dialog[open]:not(#reauth)').forEach(d => d.close())
}

export async function draw(): Promise<void> {
  closeAll()
  paint()
  const { me } = state
  if (location.origin !== state.publicURL) return wrongAddress()
  const provider = cameBack()
  if (provider) return finishSocial(provider)
  if (location.pathname === '/recover' || location.pathname === '/join') return recoverPage()
  if (location.pathname === '/reset' || location.pathname === '/link') return linkPage()
  if (location.pathname === '/problem') return problemPage(location.hash.slice(1))
  if (me && !me.enrolled) return enroll()
  if (me?.needsCode) return codeStep()
  const id = waitingFor()
  if (id && !state.setupNeeded) return signInFor(id)
  if (!me) return state.setupNeeded ? setupPage() : signIn()
  for (const [at, need, page] of routes) {
    const found = at.exec(location.pathname)
    if (found && (!need || me.can[need])) return shell(view => page(view, Number(found[1]), found[2] ?? ''))
  }
  if (location.pathname !== '/') history.replaceState(null, '', '/')
  closeWindow()
  launcher()
}
