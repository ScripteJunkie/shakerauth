import { closeMenu } from './contextmenu'
import { scroller } from './pin'
import { bottom, type Grid, put, settleAt, type Spot } from './grid'
import { $, $$ } from './ui'

/** Tiles that stay where they're put, instead of following one another. */
export interface Free {
  grid: Grid
  /** Where each tile is when the drag starts. */
  spots: Spot[]
  land: (spots: Spot[]) => void
}
/** A grid whose tiles can be picked up. Tiles are numbered by where they are in it when the drag starts. */
export interface Board {
  grid: HTMLElement
  /** Whether one tile can be dropped onto another. Leave it out when none can. */
  joins?: (from: number, into: number) => boolean
  join?: (from: number, into: number, order: number[]) => void
  drop: (order: number[]) => void
  /** Used in place of drop() when tiles can go anywhere. */
  free?: () => Free
  /** For a grid in a panel: what to carry on with when a tile is dragged out of it. */
  out?: { panel: HTMLElement; leave: (from: number) => { board: Board; from: number } }
  /** Puts everything back after Escape. */
  cancel: () => void
}
type Aim = { at: number; how: 'before' | 'after' | 'into' } | { how: 'here'; x: number; y: number }

const calm = () => matchMedia('(prefers-reduced-motion: reduce)').matches
let live = false,
  ready = false, // a finger has held a tile, and its menu is open: moving now picks the tile up
  asking = false,
  stop: (() => void) | null = null
/** Ends any drag, for when the page changes underneath it. */
export const stopDrag = () => stop?.()

/** Moves tiles by changing their styles, and slides them from where they were. */
export function slide(grid: HTMLElement, tiles: HTMLElement[], change: () => void) {
  const was = tiles.map(t => t.getBoundingClientRect())
  change()
  if (calm()) return
  const g = grid.getBoundingClientRect()
  tiles.forEach((t, i) => {
    const mx = was[i]!.left - g.left - t.offsetLeft,
      my = was[i]!.top - g.top - t.offsetTop
    if (mx || my) t.animate([{ translate: `${mx}px ${my}px` }, { translate: '0 0' }], { duration: 220, easing: 'cubic-bezier(.2,.8,.2,1)' })
  })
}
export function setSpots(grid: HTMLElement, tiles: HTMLElement[], spots: Spot[], cols: number) {
  grid.style.setProperty('--cols', String(cols))
  tiles.forEach((t, i) => {
    const s = spots[i]!
    t.style.gridArea = `${s.y + 1} / ${s.x + 1} / span ${s.h} / span ${s.w}`
  })
}
/** The size of a cell and the space between two, in pixels, and where the first one starts. */
function cells(grid: HTMLElement) {
  const css = getComputedStyle(grid),
    cols = css.gridTemplateColumns.split(' ').map(parseFloat),
    gx = parseFloat(css.columnGap),
    w = cols[0]!
  return { w, gx, h: parseFloat(css.gridAutoRows), gy: parseFloat(css.rowGap), left: (grid.clientWidth - cols.length * (w + gx) + gx) / 2 }
}

export function sortable(b: Board) {
  b.grid.addEventListener('pointerdown', e => {
    const tile = (e.target as Element).closest<HTMLElement>('.tile')
    if (tile && !e.button && !e.ctrlKey && e.isPrimary && !stop) press(b, tile, e)
  })
  b.grid.addEventListener('dragstart', e => e.preventDefault()) // the browser's own link dragging
  // Once a tile is held, moving a finger moves the tile, not the page.
  b.grid.addEventListener('touchmove', e => (live || ready) && e.cancelable && e.preventDefault(), { passive: false })
  // The browser's own long press. A tile's menu is opened by press() instead.
  b.grid.addEventListener('contextmenu', e => {
    if (!stop || asking) return
    e.preventDefault()
    e.stopPropagation()
  })
}

/** Shrinks what's held into the place it will have in a folder's tile. */
function inside(ghost: HTMLElement, target: HTMLElement): Keyframe[] {
  const fold = $('.face', target).getBoundingClientRect(),
    n = Math.min(3, $$('.fold .face', target).length || 1),
    f = $('.face', ghost).getBoundingClientRect(),
    g = ghost.getBoundingClientRect(),
    k = (fold.width * 0.33) / f.width,
    x = fold.left + fold.width * (n % 2 ? 0.54 : 0.13) - (f.left - g.left) * k,
    y = fold.top + fold.height * (n > 1 ? 0.54 : 0.13) - (f.top - g.top) * k
  return [{}, { opacity: 1, offset: 0.7 }, { translate: `${x}px ${y}px`, scale: String(k), opacity: 0 }]
}

/** The click that follows letting go isn't meant to open anything. */
function swallow() {
  const eat = (e: Event) => {
    e.preventDefault()
    e.stopPropagation()
  }
  addEventListener('click', eat, { capture: true, once: true })
  setTimeout(() => removeEventListener('click', eat, true), 60)
}

function press(start: Board, tile: HTMLElement, down: PointerEvent) {
  const end = new AbortController(),
    on = { signal: end.signal, capture: true }
  let board = start,
    tiles: HTMLElement[] = [],
    from = 0,
    order: number[] = [],
    free: Free | null = null,
    spots: Spot[] = [],
    ghost: HTMLElement | null = null,
    aim: Aim | null = null,
    aimTimer: number | undefined,
    outTimer: number | undefined,
    x = down.clientX,
    y = down.clientY,
    rest: [number, number] | null = null,
    moved = false,
    dx = 0, // from the pointer to the ghost's corner
    dy = 0
  let [startX, startY] = [x, y]
  // A finger has to hold still first, so swiping still scrolls. That opens the menu, and moving from there picks the tile up.
  const hold =
    down.pointerType === 'mouse'
      ? 0
      : window.setTimeout(() => {
          ready = true
          ;[startX, startY] = [x, y]
          asking = true
          tile.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: x, clientY: y }))
          asking = false
        }, 400)

  const place = () => {
    if (ghost) ghost.style.translate = `${x + dx}px ${y + dy}px`
  }
  const take = (b: Board, i: number) => {
    board = b
    from = i
    tiles = [...b.grid.children] as HTMLElement[]
    order = tiles.map((_, n) => n)
    aim = null
    rest = null
    free = b.free?.() ?? null
    if (!free) return
    const { grid } = free
    spots = free.spots
    slide(b.grid, tiles, () => setSpots(b.grid, tiles, spots, grid.cols))
    // Room for a new row below.
    const { h, gy } = cells(b.grid),
      rows = bottom(spots) + spots[from]!.h
    b.grid.style.minHeight = rows * (h + gy) - gy + 'px'
    b.grid.classList.add('free')
  }
  const carry = () => {
    const t = tiles[from]!,
      css = getComputedStyle(t),
      g = document.createElement('div'),
      copy = t.cloneNode(true) as HTMLElement
    ghost?.remove()
    g.id = 'ghost'
    g.className = board.grid.classList.contains('icons') ? 'icons' : 'cards'
    g.popover = 'manual' // so it's above an open folder
    g.style.width = t.offsetWidth + 'px'
    g.style.height = t.offsetHeight + 'px'
    g.style.setProperty('--ox', -dx + 'px')
    g.style.setProperty('--oy', -dy + 'px')
    g.style.setProperty('--sz', css.getPropertyValue('--sz'))
    copy.style.color = css.color
    copy.style.textShadow = css.textShadow
    g.append(copy)
    document.body.append(g)
    g.showPopover()
    ghost = g
    t.classList.add('held')
    place()
  }
  const lift = () => {
    live = true
    take(board, [...board.grid.children].indexOf(tile))
    const r = tile.getBoundingClientRect()
    dx = r.left - x
    dy = r.top - y
    carry()
    document.documentElement.classList.add('dragging')
    requestAnimationFrame(scroll)
  }

  /** Moves the held tile, and slides the others to their new places. */
  const reorder = (at: number, after: boolean) => {
    const next = order.filter(i => i !== from)
    next.splice(next.indexOf(at) + (after ? 1 : 0), 0, from)
    if (next.join() === order.join()) return
    slide(board.grid, tiles, () => {
      order = next
      order.forEach((i, n) => (tiles[i]!.style.order = String(n)))
    })
  }
  const show = (next: Spot[]) => {
    if (JSON.stringify(next) === JSON.stringify(spots)) return
    slide(board.grid, tiles, () => setSpots(board.grid, tiles, (spots = next), free!.grid.cols))
  }
  /** Does what the aim says. */
  const act = (a: Aim) => {
    if (a.how === 'here') show(put(free!.grid, free!.spots, from, a.x, a.y))
    else if (a.how === 'into') free && show(free.spots)
    else reorder(a.at, a.how === 'after')
  }
  /** The same on a board where tiles can go anywhere: the cell under the pointer, or under the corner of something bigger. */
  const lookFree = (f: Free): Aim => {
    const g = board.grid.getBoundingClientRect(),
      c = cells(board.grid),
      px = x - g.left - c.left,
      py = y - g.top,
      one = c.w + c.gx,
      row = c.h + c.gy,
      s = f.spots[from]!,
      small = s.w * s.h === f.grid.app[0] * f.grid.app[1]
    if (small)
      for (const [at, t] of f.spots.entries()) {
        const side = (px - t.x * one) / (t.w * one - c.gx),
          down = (py - t.y * row) / (t.h * row - c.gy)
        if (at !== from && side > 0.2 && side < 0.8 && down > 0 && down < 1 && board.joins?.(from, at)) return { at, how: 'into' }
      }
    if (small) return { how: 'here', x: within(f, s, Math.floor((px + c.gx / 2) / one / s.w) * s.w), y: Math.max(0, Math.floor((py + c.gy / 2) / row)) }
    return { how: 'here', ...settleAt(f.grid, f.spots, from, within(f, s, Math.round((x + dx - g.left - c.left) / one)), (y + dy - g.top) / row) }
  }
  const within = (f: Free, s: Spot, x: number) => Math.max(0, Math.min(f.grid.cols - s.w, x))
  const look = (): Aim | null => {
    if (free) return lookFree(free)
    const g = board.grid.getBoundingClientRect(),
      px = x - g.left,
      py = y - g.top
    let at = -1,
      near = Infinity
    tiles.forEach((t, i) => {
      // Not getBoundingClientRect, which would follow tiles that are still sliding.
      const d = Math.hypot(Math.max(t.offsetLeft - px, 0, px - t.offsetLeft - t.offsetWidth), Math.max(t.offsetTop - py, 0, py - t.offsetTop - t.offsetHeight))
      if (d < near) [at, near] = [i, d]
    })
    if (at < 0 || at === from) return null
    const t = tiles[at]!,
      side = (px - t.offsetLeft) / t.offsetWidth
    if (!near && side > 0.22 && side < 0.78 && board.joins?.(from, at)) return { at, how: 'into' }
    return { at, how: side < 0.5 ? 'before' : 'after' }
  }
  const mark = (a: Aim | null) => {
    const into = a?.how === 'into' ? a.at : -1
    tiles.forEach((t, i) => t.classList.toggle('into', i === into))
    ghost?.classList.toggle('joins', into >= 0)
  }
  const follow = () => {
    // Tiles just moved, so what's under the pointer changed without anyone aiming at it.
    if (rest && Math.hypot(x - rest[0], y - rest[1]) < 14) return
    rest = null
    const a = look()
    if (JSON.stringify(a) === JSON.stringify(aim)) return
    clearTimeout(aimTimer)
    aim = a
    mark(a)
    // A short wait, so tiles don't jump about while something is dragged across them.
    if (a && (free || a.how !== 'into'))
      aimTimer = window.setTimeout(() => {
        act(a)
        if (free) return
        aim = null
        rest = [x, y]
      }, 90)
  }
  const outside = () => {
    const { out } = board
    if (!out) return
    const r = out.panel.getBoundingClientRect(),
      gone = x < r.left || x > r.right || y < r.top || y > r.bottom
    if (!gone) {
      clearTimeout(outTimer)
      outTimer = undefined
    } else outTimer ??= window.setTimeout(leave, 180)
  }
  const leave = () => {
    const { out } = board
    clearTimeout(outTimer)
    clearTimeout(aimTimer)
    if (!out) return
    const to = out.leave(from)
    take(to.board, to.from)
    const t = tiles[from]!
    dx = -t.offsetWidth / 2
    dy = -t.offsetHeight / 2
    carry()
    follow()
  }
  // Near the top or bottom of the screen, the page scrolls by itself.
  const scroll = () => {
    if (!live) return
    const by = y < 60 ? y - 60 : y > innerHeight - 60 ? y - innerHeight + 60 : 0
    if (by && !board.out) {
      scroller().scrollBy(0, by / 5)
      follow()
    }
    requestAnimationFrame(scroll)
  }

  const finish = () => {
    clearTimeout(hold)
    clearTimeout(aimTimer)
    clearTimeout(outTimer)
    end.abort()
    live = ready = false
    stop = null
    document.documentElement.classList.remove('dragging')
  }
  const settle = () => {
    ghost?.remove()
    tiles.forEach(t => {
      t.classList.remove('held', 'into')
      t.style.order = ''
    })
    board.grid.classList.remove('free')
    board.grid.style.minHeight = ''
  }
  const cancel = () => {
    const was = live
    finish()
    settle()
    if (was) board.cancel()
  }
  stop = cancel

  const drop = async () => {
    const { out } = board
    if (out && outTimer) leave() // let go outside before it had moved out
    const a = aim
    clearTimeout(aimTimer)
    if (a) act(a)
    const into = a?.how === 'into' ? a.at : -1
    finish()
    swallow()
    if (ghost && !calm()) {
      stop = () => {} // nothing else can be picked up until it lands
      const g = board.grid.getBoundingClientRect(),
        t = tiles[from]!
      ghost.classList.add('landing')
      const goal = into < 0 ? { translate: `${g.left + t.offsetLeft}px ${g.top + t.offsetTop}px` } : inside(ghost, tiles[into]!)
      await ghost.animate(goal, { duration: into < 0 ? 200 : 260, easing: 'cubic-bezier(.3,.7,.2,1)', fill: 'forwards' }).finished.catch(() => {})
      stop = null
      if (!board.grid.isConnected) return settle() // the page changed meanwhile
    }
    settle()
    if (into >= 0) board.join?.(from, into, order)
    else if (free) free.land(spots)
    else board.drop(order)
  }

  addEventListener(
    'pointermove',
    e => {
      if (e.pointerId !== down.pointerId) return
      x = e.clientX
      y = e.clientY
      moved ||= Math.hypot(x - startX, y - startY) >= (ready ? 10 : 6)
      if (!moved) return
      if (!live) {
        if (down.pointerType !== 'mouse' && !ready) return cancel()
        closeMenu()
        lift()
      }
      place()
      outside()
      follow()
    },
    on,
  )
  addEventListener(
    'pointerup',
    e => {
      if (e.pointerId !== down.pointerId) return
      if (live) return void drop()
      if (ready) swallow() // the menu stays open
      cancel()
    },
    on,
  )
  addEventListener('pointercancel', e => e.pointerId === down.pointerId && cancel(), on)
  addEventListener('blur', cancel, { signal: end.signal })
  addEventListener(
    'keydown',
    e => {
      if (!live) return
      e.preventDefault()
      e.stopPropagation()
      if (e.key === 'Escape') cancel()
    },
    on,
  )
}

/** Shift and an arrow key moves the focused tile, for anyone not using a pointer. */
export function movable(b: Board) {
  b.grid.addEventListener('keydown', e => {
    const by = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[e.key],
      tile = (e.target as Element).closest<HTMLElement>('.tile')
    if (!by || !tile || !e.shiftKey || stop) return
    e.preventDefault()
    const tiles = [...b.grid.children] as HTMLElement[],
      i = tiles.indexOf(tile),
      free = b.free?.()
    if (free) {
      const { spots, grid } = free,
        s = spots[i]!,
        next = put(grid, spots, i, s.x + by[0]! * (s.w === grid.app[0] ? s.w : 1), s.y + by[1]!)
      if (JSON.stringify(next) === JSON.stringify(spots)) return
      slide(b.grid, tiles, () => setSpots(b.grid, tiles, next, grid.cols))
      free.land(next)
    } else {
      const across = tiles.filter(t => t.offsetTop === tiles[0]!.offsetTop).length,
        to = i + by[0]! + by[1]! * across,
        order = tiles.map((_, i) => i)
      if (to < 0 || to >= order.length) return
      order.splice(to, 0, ...order.splice(i, 1))
      b.drop(order)
    }
    tile.focus()
    tile.scrollIntoView({ block: 'nearest' })
  })
}
