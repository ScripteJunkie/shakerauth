import { type Html, html } from './ui'

// Shades drawn as dots of one color, placed by an ordered pattern.

const bayer = [
  0, 32, 8, 40, 2, 34, 10, 42, 48, 16, 56, 24, 50, 18, 58, 26, 12, 44, 4, 36, 14, 46, 6, 38, 60, 28, 52, 20, 62, 30, 54, 22, 3, 35, 11, 43, 1, 33, 9, 41, 51,
  19, 59, 27, 49, 17, 57, 25, 15, 47, 7, 39, 13, 45, 5, 37, 63, 31, 55, 23, 61, 29, 53, 21,
]

/** `shade` says how much of a place is covered, from 0 to 1. */
export function dither(wide: number, high: number, shade: (x: number, y: number) => number, cls = ''): Html {
  let d = ''
  for (let y = 0; y < high; y++)
    for (let x = 0, run = 0; x <= wide; x++) {
      if (x < wide && shade(x + 0.5, y + 0.5) * 64 > bayer[(y % 8) * 8 + (x % 8)]! + 0.5) run++
      else if (run) {
        d += `M${x - run} ${y}h${run}v1h-${run}z`
        run = 0
      }
    }
  return html`<svg class="dither ${cls}" viewBox="0 0 ${wide} ${high}" preserveAspectRatio="none" aria-hidden="true"><path d="${d}"/></svg>`
}
/** A ball lit from the upper left. `lit` turns the light round it, from behind at 0 to in front at 1. */
export const ball = (size: number, lit = 0.75) => {
  const a = (lit - 0.5) * Math.PI,
    [lx, ly, lz] = [-0.62 * Math.cos(a), -0.5 * Math.cos(a), Math.sin(a)],
    long = Math.hypot(lx, ly, lz)
  return dither(
    size,
    size,
    (px, py) => {
      const x = (px / size) * 2 - 1,
        y = (py / size) * 2 - 1,
        r = x * x + y * y
      if (r > 1) return 0
      const z = Math.sqrt(1 - r),
        light = Math.max(0, (x * lx + y * ly + z * lz) / long)
      return 0.06 + 0.98 * light ** 0.85
    },
    'ball',
  )
}
