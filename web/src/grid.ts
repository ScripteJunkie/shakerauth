import type { Slot } from './types'

// Where tiles go on the launcher. Everything here is counted in cells, and nothing touches the page.

/** A tile's place and how many cells it covers. */
export interface Spot {
  x: number
  y: number
  w: number
  h: number
}
export type View = 'cards' | 'icons'
/** How the launcher is divided at one size of screen. */
export interface Grid {
  view: View
  /** How many tiles fit side by side. Each number has its own arrangement. */
  fit: number
  /** How many cells across. */
  cols: number
  /** What an app, a small widget and a medium one cover. */
  app: readonly [number, number]
  small: readonly [number, number]
  medium: readonly [number, number]
}

/** On a phone a card is as wide as the screen, and widgets are half of it. */
export const gridOf = (view: View, fit: number): Grid =>
  view === 'icons'
    ? { view, fit, cols: fit, app: [1, 1], small: [2, 2], medium: [4, 2] }
    : fit === 1
      ? { view, fit, cols: 2, app: [2, 1], small: [1, 2], medium: [2, 2] }
      : { view, fit, cols: fit, app: [1, 1], small: [1, 3], medium: [2, 3] }

const sizeOf = (g: Grid, s: Slot) => (s.widget ? g[s.widget.size] : g.app)
const keyOf = (view: View, fit: number) => view + fit

export const hits = (a: Spot, b: Spot) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h
const free = (s: Spot, taken: Spot[]) => !taken.some(t => hits(s, t))
export const bottom = (l: Spot[]) => Math.max(0, ...l.map(s => s.y + s.h))
/** From the top left, along each row. */
export const reading = (spots: Spot[]) => spots.map((_, i) => i).sort((a, b) => spots[a]!.y - spots[b]!.y || spots[a]!.x - spots[b]!.x)

/** The free place nearest to one, by how far it looks: a card is about three times as wide as it is high. */
function nearest(g: Grid, to: Spot, taken: Spot[]): Spot {
  const wide = g.view === 'cards' && g.fit > 1 ? 2.8 : 1,
    end = Math.max(bottom(taken), to.y) + 1
  let best = { ...to, x: 0, y: end },
    far = Infinity
  for (let y = 0; y <= end; y++)
    for (let x = 0; x + to.w <= g.cols; x++) {
      const s = { ...to, x, y },
        d = Math.abs(x - to.x) * wide + Math.abs(y - to.y) + (y < to.y ? 0.1 : 0)
      if (d < far && free(s, taken)) [best, far] = [s, d]
    }
  return best
}
/** A free place for one more app, near another tile. */
export const beside = (g: Grid, spots: Spot[], i: number) => nearest(g, { ...spots[i]!, w: g.app[0], h: g.app[1] }, spots)
const cost = (g: Grid, from: Spot[], to: Spot[]) =>
  to.reduce((n, s, i) => n + Math.abs(s.x - from[i]!.x) * (g.view === 'cards' ? 2.8 : 1) + Math.abs(s.y - from[i]!.y), 0)

/**
 * Where everything goes when one tile is put somewhere. Only what's in its way moves: into the place it left
 * if that's big enough, or else to the nearest free place or down, whichever is less of a change.
 */
export function put(g: Grid, spots: Spot[], held: number, x: number, y: number): Spot[] {
  const was = spots[held]!,
    others = spots.filter((_, i) => i !== held),
    at: Spot = { ...was, x: Math.max(0, Math.min(g.cols - was.w, x)), y: Math.max(0, Math.min(bottom(others), y)) },
    moved = spots.map((s, i) => (i === held ? at : s)),
    order = reading(spots).filter(i => i !== held),
    hit = order.filter(i => hits(spots[i]!, at)),
    still = [at, ...order.filter(i => !hit.includes(i)).map(i => spots[i]!)]
  if (!hit.length) return moved

  const swap = [...moved],
    taken = [...still]
  const swapped = hit.every(i => {
    const s = spots[i]!,
      inside: Spot[] = [{ ...s, x: was.x + s.x - at.x, y: was.y + s.y - at.y }]
    for (let dy = 0; dy + s.h <= was.h; dy++) for (let dx = 0; dx + s.w <= was.w; dx++) inside.push({ ...s, x: was.x + dx, y: was.y + dy })
    const to = inside.find(p => p.x >= was.x && p.y >= was.y && p.x + p.w <= was.x + was.w && p.y + p.h <= was.y + was.h && free(p, taken))
    if (to) taken.push((swap[i] = to))
    return to
  })
  if (swapped) return swap

  const near = [...moved],
    full = [...still]
  for (const i of hit) full.push((near[i] = nearest(g, spots[i]!, full)))

  const down = [...moved],
    done = [at]
  // Top to bottom, each one just clear of those above it that already moved.
  for (const i of order) {
    const s = { ...spots[i]! }
    for (let b; (b = done.find(d => hits(s, d)));) s.y = b.y + b.h
    if (s.y !== spots[i]!.y) done.push(s)
    down[i] = s
  }
  const clash = down.some((a, i) => down.some((b, j) => i < j && hits(a, b)))
  return clash || cost(g, spots, near) <= cost(g, spots, down) ? near : down
}

/** The row for something big that's held at a height between two: a little further off if that leaves other tiles alone. */
export function settleAt(g: Grid, spots: Spot[], held: number, x: number, y: number) {
  const was = spots[held]!
  let best = 0,
    least = Infinity
  for (let row = Math.max(0, Math.ceil(y - 1.2)); row <= Math.max(0, y + 1.2); row++) {
    const pushed = put(g, spots, held, x, row).filter((s, i) => i !== held && (s.x !== spots[i]!.x || s.y !== spots[i]!.y) && !hits(s, was)),
      far = Math.abs(row - y) + pushed.reduce((n, s) => n + s.w * s.h * 0.4, 0)
    if (far < least) [best, least] = [row, far]
  }
  return { x, y: best }
}

/**
 * Packs tiles in about the order given, without gaps between them. Widgets line up in bands as high as they are,
 * and apps are stacked beside them. Whatever doesn't fill a band goes to the end.
 */
export function pack(g: Grid, list: Slot[]): Spot[] {
  const [aw, ah] = g.app,
    high = g.small[1],
    queue = list.map((_, i) => i),
    bands: { at: [number, Spot][]; h: number; gaps: number }[] = []
  while (queue.length) {
    const at: [number, Spot][] = [],
      apps: number[] = [],
      stacks: number[] = [], // where each stack of apps starts
      fits = high / ah
    let x = 0
    for (const i of [...queue]) {
      const s = list[i]!
      if (s.widget) {
        const [w, h] = sizeOf(g, s)
        if (x + w > g.cols) continue
        at.push([i, { x, y: 0, w, h }])
        x += w
      } else {
        if (apps.length === stacks.length * fits) {
          if (x + aw > g.cols) continue
          stacks.push(x)
          x += aw
        }
        apps.push(i)
      }
      queue.splice(queue.indexOf(i), 1)
    }
    const alone = !at.length
    // Apps spread out over what nothing else needs.
    for (; apps.length && x + aw <= g.cols; x += aw) stacks.push(x)
    const together = stacks.every((s, i) => !i || s === stacks[i - 1]! + aw)
    apps.forEach((i, n) => {
      const [col, row] = together ? [n % stacks.length, Math.floor(n / stacks.length)] : [Math.floor(n / fits), n % fits]
      at.push([i, { x: stacks[col]!, y: row * ah, w: aw, h: ah }])
    })
    const h = alone ? Math.ceil(apps.length / stacks.length) * ah : high
    bands.push({ at, h, gaps: g.cols * h - at.reduce((n, [, s]) => n + s.w * s.h, 0) })
  }
  const out: Spot[] = []
  let y = 0
  for (const b of [...bands].sort((a, b) => a.gaps - b.gaps)) {
    for (const [i, s] of b.at) out[i] = { ...s, y: s.y + y }
    y += b.h
  }
  return out
}

export interface Arrangement {
  grid: Grid
  /** What it's remembered under. */
  key: string
  /** One for each slot. */
  spots: Spot[]
  /** Whether someone arranged it, or it was packed. */
  own: boolean
  /** How many tiles fit side by side on this screen, which may be more than were arranged. */
  fits: number
  /** Columns shown. One less when that's what it takes to center a few tiles. */
  cols: number
}

/** The narrowest arrangement a screen takes. Bigger or smaller icons still use the one from before, but never a phone's. */
const least = (view: View, fit: number) => (view === 'icons' ? Math.min(fit, Math.max(5, fit - 2)) : fit)
function pick(view: View, fit: number, list: Slot[]) {
  for (let n = fit; n >= least(view, fit); n--) if (list.some(s => s.at?.[keyOf(view, n)])) return n
}

/** Where every slot goes on this screen: where it was put, or else wherever there's room. */
export function arrange(list: Slot[], view: View, fit: number): Arrangement {
  const own = pick(view, fit, list),
    grid = gridOf(view, own ?? fit),
    key = keyOf(view, own ?? fit)
  if (!own) {
    const spots = pack(grid, list),
      used = Math.max(0, ...spots.map(s => s.x + s.w)),
      spare = grid.cols - used,
      by = Math.floor(spare / 2)
    return { grid, key, fits: fit, own: false, cols: grid.cols - (spare % 2), spots: spots.map(s => ({ ...s, x: s.x + by })) }
  }
  const taken: Spot[] = [],
    spots: (Spot | undefined)[] = list.map(s => {
      const at = s.at?.[key]
      if (!at) return
      const [w, h] = sizeOf(grid, s),
        spot = { x: at[0], y: at[1], w, h }
      // A widget may have been made bigger since.
      if (spot.x + w > grid.cols || !free(spot, taken)) return
      taken.push(spot)
      return spot
    })
  const all = list.map((s, i) => {
    const had = spots[i]
    if (had) return had
    const [w, h] = sizeOf(grid, s),
      at = s.at?.[key],
      spot = at ? nearest(grid, { x: Math.min(at[0], grid.cols - w), y: at[1], w, h }, taken) : first(grid, w, h, taken)
    taken.push(spot)
    return spot
  })
  // Nothing is left of the first rows when their apps are gone.
  const top = Math.min(...all.map(s => s.y))
  return { grid, key, fits: fit, own: true, cols: grid.cols, spots: all.map(s => ({ ...s, y: s.y - top })) }
}
function first(g: Grid, w: number, h: number, taken: Spot[]): Spot {
  for (let y = 0; ; y++)
    for (let x = 0; x + w <= g.cols; x++) {
      const s = { x, y, w, h }
      if (free(s, taken)) return s
    }
}

/** Remembers an arrangement in the slots themselves. */
export function remember(list: Slot[], key: string, spots: Spot[]) {
  const top = Math.min(...spots.map(s => s.y))
  list.forEach((s, i) => (s.at = { ...s.at, [key]: [spots[i]!.x, spots[i]!.y - top] }))
}
/** Goes back to packing for this screen. */
export function forgetPlaces(list: Slot[], view: View, fit: number) {
  const gone: string[] = []
  for (let n = fit; n >= least(view, fit); n--) gone.push(keyOf(view, n))
  for (const s of list) s.at = Object.fromEntries(Object.entries(s.at ?? {}).filter(([k]) => !gone.includes(k)))
}
