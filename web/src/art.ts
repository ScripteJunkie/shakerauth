import { Html, html, raw } from './ui'

// Weather drawn in dots: each one's size is how much of the picture is there.
const W = 34,
  H = 17
type Shade = (x: number, y: number) => number
const clamp = (n: number) => Math.max(0, Math.min(1, n))
const disc = (x: number, y: number, cx: number, cy: number, r: number) => clamp(r - Math.hypot(x - cx, y - cy) + 0.5)

/** A cloud, lit from above and fading out to the left. */
const cloud =
  (dy = 0, dx = 0): Shade =>
  (x, y) => {
    const X = x - dx,
      Y = y - dy
    const body = Math.max(
      disc(X, Y, 17, 6.5, 5.4),
      disc(X, Y, 23, 8, 4),
      disc(X, Y, 11, 9, 3.6),
      disc(X, Y, 27, 10.4, 2.7),
      X > 7.5 && X < 28 && Y > 7 && Y < 13 ? 1 : 0,
    )
    return Y > 12.9 ? 0 : body * clamp(1.12 - (Y - 1) / 17) * clamp(0.35 + X / 20)
  }
const sun =
  (cx: number, cy: number, r: number): Shade =>
  (x, y) => {
    const d = Math.hypot(x - cx, y - cy)
    return d < r ? 1 - (d / r) * 0.12 : clamp(0.62 - (d - r) / (r * 1.15))
  }
const moon =
  (cx: number, cy: number, r: number): Shade =>
  (x, y) =>
    disc(x, y, cx, cy, r) * (1 - disc(x, y, cx + r * 0.55, cy - r * 0.35, r * 0.85))
/** Placed by hand: a few bright ones, most of them faint, and no two in line. */
const stars =
  (...l: [x: number, y: number, bright: number][]): Shade =>
  (x, y) =>
    l.find(s => s[0] === x && s[1] === y)?.[2] ?? 0
/** What falls out of a cloud, below it. */
const falling =
  (every: number, slant: number, size: number, gap: number): Shade =>
  (x, y) =>
    y < 11 || x < 9 || x > 27 ? 0 : (x + Math.floor(y * slant)) % every === 0 && (y + x) % gap !== 0 ? size : 0
const bolt: Shade = (x, y) => (y < 9 ? 0 : (y < 13 ? Math.abs(x - (20 - (y - 9) * 0.9)) < 1.6 : Math.abs(x - (20.5 - (y - 12) * 0.9)) < 1.1) ? 1 : 0)
const either =
  (...l: Shade[]): Shade =>
  (x, y) =>
    Math.max(...l.map(f => f(x, y)))
/** The front one hides what's behind it. */
const over =
  (front: Shade, back: Shade): Shade =>
  (x, y) =>
    front(x, y) || back(x, y)

const pictures: Record<string, [Shade, Shade?]> = {
  sun: [() => 0, sun(17, 8, 5)],
  moon: [
    either(
      moon(17, 8, 7),
      stars([2, 4, 0.7], [6, 10, 0.4], [4, 15, 0.32], [8, 1, 0.34], [21, 6, 0.6], [25, 13, 0.36], [27, 2, 0.42], [31, 8, 0.8], [29, 16, 0.3], [0, 11, 0.28]),
    ),
  ],
  cloudSun: [cloud(3, -3), sun(25, 5, 3.6)],
  cloudMoon: [over(cloud(3, -3), either(moon(26, 5, 4.4), stars([32, 9, 0.7], [20, 1, 0.42], [31, 1, 0.34], [5, 3, 0.45], [28, 14, 0.32], [1, 7, 0.3])))],
  cloud: [cloud(2)],
  fog: [(x, y) => (y % 3 === 1 ? clamp(Math.sin((x + y * 5) / 5) * 0.4 + 0.45) : 0)],
  drizzle: [either(cloud(-1), falling(4, 0.5, 0.45, 3))],
  rain: [either(cloud(-1), falling(3, 1, 0.62, 5))],
  snow: [either(cloud(-1), (x, y) => (y > 11 && x > 8 && x < 28 && (x + y * 2) % 5 === 0 && y % 2 === 0 ? 0.8 : 0))],
  storm: [cloud(-1), bolt],
}
const made = new Map<string, Html>()
export function dots(name: string): Html {
  let art = made.get(name)
  if (!art) {
    const [main, lit] = pictures[name] ?? pictures.cloud!
    let s = ''
    for (let y = 0; y < H; y++)
      for (let x = 0; x < W; x++) {
        const a = main(x, y),
          b = a ? 0 : (lit?.(x, y) ?? 0),
          r = Math.max(a, b) * 0.44
        if (r > 0.06) s += `<circle cx="${x + 0.5}" cy="${y + 0.5}" r="${r.toFixed(2)}"${b ? ' class="lit"' : ''}/>`
      }
    art = html`<svg class="dots" viewBox="0 0 ${W} ${H}" aria-hidden="true">${raw(s)}</svg>`
    made.set(name, art)
  }
  return art
}
