import { api, said } from './api'
import { play } from './scenes'
import { state } from './state'
import { matchTone } from './tone'
import type { Clock, Look } from './types'
import { toast } from './ui'

type Kind = 'art' | 'space' | 'animated' | 'gradient' | 'shape'
interface Wall {
  id: string
  name: string
  kind: Kind
  /** The color that goes with it, for the clock and widgets that match. */
  tint: string
  /** How much to darken it so white text stays readable. Only pictures need it. */
  dim: number
}
const wall = (kind: Kind, id: string, name: string, tint: string, dim = 0): Wall => ({ id, name, kind, tint, dim })
export const walls: Wall[] = [
  wall('art', 'yosemite', 'Mount Starr King', '#d9d2a8', 0.08),
  wall('art', 'twilight', 'Twilight in the Wilderness', '#f0a06a', 0.05),
  wall('art', 'autumn', 'Schroon Mountain', '#f0b080', 0.12),
  wall('art', 'andes', 'Heart of the Andes', '#e8d49a', 0.18),
  wall('art', 'wave', 'The Great Wave', '#f5cdb8', 0.26),
  wall('art', 'fuji', 'Shower Below the Summit', '#f0b59a', 0.2),
  wall('art', 'wheat', 'Wheat Field with Cypresses', '#f0d27a', 0.28),
  wall('art', 'cliff', 'Cliff Walk at Pourville', '#b5dcd0', 0.24),
  wall('art', 'haystacks', 'Stacks of Wheat', '#f5c0b0', 0.2),
  wall('space', 'nebula', 'Cosmic Cliffs', '#f5b48a', 0.12),
  wall('space', 'saturn', 'Saturn', '#d8d69a'),
  wall('space', 'earthset', 'Earthset', '#b8d0ea'),
  wall('space', 'mars', 'Mars', '#eab09a', 0.12),
  wall('space', 'atoll', 'Bahama Banks', '#a5ecec', 0.16),
  wall('space', 'bahamas', 'The Bahamas', '#a8dcf5', 0.2),
  wall('space', 'starfield', 'Milky Way', '#a5d0ea'),
  wall('space', 'lights', 'Red Aurora', '#a8ecc8', 0.12),
  wall('space', 'daybreak', 'Daybreak', '#b5d5f5'),
  wall('animated', 'aurora', 'Aurora', '#b58cf0'),
  wall('animated', 'silk', 'Silk', '#c79af5'),
  wall('animated', 'waves', 'Waves', '#8fd8b4'),
  wall('animated', 'glass', 'Glass', '#a99bff'),
  wall('animated', 'drift', 'Drift', '#eaa878'),
  wall('animated', 'liquid', 'Liquid', '#f07fa8'),
  wall('animated', 'ribbons', 'Ribbons', '#f08a80'),
  wall('animated', 'dots', 'Dots', '#e8a06a'),
  wall('animated', 'contours', 'Contours', '#7fb5b0'),
  wall('gradient', 'orchid', 'Orchid', '#f59ac4'),
  wall('gradient', 'dusk', 'Dusk', '#f5b8a8'),
  wall('gradient', 'tide', 'Tide', '#74c2b8'),
  wall('gradient', 'coral', 'Coral', '#f0bf85'),
  wall('gradient', 'fern', 'Fern', '#c9c878'),
  wall('gradient', 'honey', 'Honey', '#f0c46a'),
  wall('gradient', 'flare', 'Flare', '#f7a85c'),
  wall('gradient', 'halo', 'Halo', '#e0a184'),
  wall('gradient', 'smoke', 'Smoke', '#d2d2d6'),
  wall('shape', 'bloom', 'Bloom', '#8cc4ff'),
  wall('shape', 'orbs', 'Orbs', '#ffb070'),
  wall('shape', 'loops', 'Loops', '#5fc0e8'),
  wall('shape', 'blocks', 'Blocks', '#f58a72'),
  wall('shape', 'arches', 'Arches', '#f2a65a'),
  wall('shape', 'ember', 'Ember', '#ffa24d'),
  wall('shape', 'lagoon', 'Lagoon', '#5cc2b8'),
  wall('shape', 'moss', 'Moss', '#b5c267'),
  wall('shape', 'slate', 'Slate', '#a9adc6'),
]
/** Wallpapers that are gone, and what replaces each one. */
const replaced: Record<string, string> = {
  dunes: 'ember',
  stars: 'aurora',
  rain: 'glass',
  clouds: 'dusk',
  lake: 'yosemite',
  highlands: 'autumn',
  coast: 'cliff',
  peaks: 'andes',
  pines: 'yosemite',
  sunset: 'twilight',
}
/** A wallpaper as a CSS image. For an animated one, that's a still. */
export const wallImage = (id: string, size: '' | '-thumb' = '') => `url(/wallpapers/${id}${size}.jpg)`
export const clockDefaults: Clock = { style: '', weight: 500, round: 90, size: 84, color: '', date: '', font: '' }
const defaults: Look = {
  wallpaper: 'yosemite',
  dim: 0.08,
  blur: 0,
  size: 80,
  view: 'cards',
  theme: '',
  hideClock: false,
  hideSearch: false,
  hideNames: false,
  clock: clockDefaults,
  rev: 0,
  newTab: false,
  hours: '',
  units: '',
  asked: false,
}
const styles: string[] = ['', 'outline', 'glass', 'dots'] satisfies Clock['style'][]
/** Saved settings, with something in place of what's missing or no longer exists. */
const filled = (saved: Partial<Look>): Look => {
  const l = { ...defaults, ...saved },
    // The time format used to be the clock's own.
    { hours, ...own } = (l.clock ?? {}) as Partial<Clock> & { hours?: Look['hours'] },
    clock = { ...clockDefaults, ...own }
  if (!styles.includes(clock.style)) clock.style = ''
  return { ...l, clock, hours: saved.hours ?? hours ?? '', wallpaper: replaced[l.wallpaper] ?? l.wallpaper }
}
export let look = { ...defaults }

export const phone = matchMedia('(max-width: 600px)')
/** Apps are always icons on a phone. */
export const view = () => (phone.matches ? 'icons' : look.view)

export function paint() {
  const own = look.wallpaper === 'own'
  const s = document.documentElement.style
  // Your own image needs you to be signed in, so the sign-in page falls back to a built-in one.
  const shown = own && !state.me ? 'yosemite' : look.wallpaper
  s.setProperty('--img', own && state.me ? `url(/api/wallpaper?rev=${look.rev})` : wallImage(shown))
  play(shown)
  matchTone(
    own && state.me ? `url(/api/wallpaper?rev=${look.rev})` : wallImage(shown, '-thumb'),
    own && !state.me ? 0.08 : look.dim,
    own && state.me ? undefined : walls.find(w => w.id === shown)?.tint,
  )
  s.setProperty('--shade', own || ['art', 'space'].includes(walls.find(w => w.id === shown)?.kind ?? '') ? '0.3' : '0')
  s.setProperty('--dim', String(own && !state.me ? 0.08 : look.dim))
  s.setProperty('--blur', look.blur + 'px')
  document.documentElement.classList.toggle('nameless', look.hideNames)
  s.setProperty('--sz', look.size + 'px')
  s.setProperty('--cell', Math.max(112, look.size + 52) + 'px')
  document.documentElement.dataset.theme = look.theme || (matchMedia('(prefers-color-scheme:dark)').matches ? 'dark' : 'light')
}
matchMedia('(prefers-color-scheme:dark)').addEventListener('change', paint)
let saveTimer: number | undefined
export function saveLook() {
  paint()
  keepTheme()
  clearTimeout(saveTimer)
  saveTimer = window.setTimeout(() => api('PUT', '/api/prefs', look).catch(e => toast(said(e))), 400)
}

export function useLook(prefs: Partial<Look>) {
  clearTimeout(saveTimer) // a change made by whoever was here before
  look = filled(prefs)
  keepTheme()
}
/** The only setting this browser keeps, so the next page doesn't open in the wrong colors. See theme.ts. */
function keepTheme() {
  try {
    if (look.theme) localStorage.theme = look.theme
    else localStorage.removeItem('theme')
  } catch {
    /* storage is optional */
  }
}
