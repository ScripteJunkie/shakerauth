import { api, said } from './api'
import { state, user } from './state'
import type { Slot } from './types'
import { toast } from './ui'

/** Where everything goes: the saved order without apps they can't open any more, then apps they haven't placed yet. */
export function slots(): Slot[] {
  const left = new Set(state.apps.map(a => a.id))
  const placed = user().layout.map(s => ({ ...s, apps: s.apps.filter(id => left.delete(id)) }))
  return [...placed.filter(filled), ...[...left].map(id => ({ folder: '', apps: [id] }))]
}

/** A folder everything was taken out of isn't kept. */
export const filled = (s: Slot) => s.apps.length > 0 || !!s.widget
export const appsIn = (s: Slot) => s.apps.flatMap(id => state.apps.find(a => a.id === id) ?? [])

let saving: Promise<unknown> = Promise.resolve()
export function saveSlots(list: Slot[]) {
  const layout = list.filter(filled).map(s => ({ ...s, apps: [...s.apps] }))
  user().layout = layout
  // One at a time, so an older order never lands on top of a newer one.
  saving = saving.then(() => api('PUT', '/api/layout', { layout })).catch(e => toast(said(e)))
}

/** Puts one slot's apps into another. Two apps make a folder, named after the category they share. */
export function join(into: Slot, from: Slot) {
  if (!into.folder) {
    const [a, b] = [...appsIn(into), ...appsIn(from)].map(x => x.category)
    into.folder = (a === b && a) || 'New folder'
  }
  into.apps.push(...from.apps)
  from.apps = []
}
