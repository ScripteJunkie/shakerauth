// Colors that go with the wallpaper: one for the clock and three for widgets.
// Each of ours has its own, and it's worked out for anyone's own picture.

/** What was worked out for each wallpaper. */
const known = new Map<string, Promise<Tone>>()
let latest = ''

const linear = (v: number) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4)
/** Lightness, and how colorful it is toward red or green and toward yellow or blue. From Björn Ottosson's Oklab. */
function lab(r: number, g: number, b: number): Lab {
  const [R, G, B] = [linear(r / 255), linear(g / 255), linear(b / 255)],
    l = Math.cbrt(0.4122214708 * R + 0.5363325363 * G + 0.0514459929 * B),
    m = Math.cbrt(0.2119034982 * R + 0.6806995451 * G + 0.1073969566 * B),
    s = Math.cbrt(0.0883024619 * R + 0.2817188376 * G + 0.6299787005 * B)
  return [
    0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s,
    1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s,
    0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s,
  ]
}
interface Tone {
  clock: string
  bg: string
  fg: string
  hot: string
}
const apart = (a: number, b: number) => Math.abs(((a - b + 540) % 360) - 180)

type Lab = [number, number, number]
const hueOf = (c: Lab) => ((Math.atan2(c[2], c[1]) * 180) / Math.PI + 360) % 360
/** Everything that goes with one color. */
function shades(c: Lab, light: boolean): Tone {
  const hue = hueOf(c).toFixed(1),
    strong = Math.hypot(c[1], c[2]),
    of = (l: number, most: number) => `oklch(${l.toFixed(3)} ${Math.min(most, strong).toFixed(3)} ${hue})`
  return { clock: light ? of(0.32, 0.08) : of(0.94, 0.05), bg: of(c[0], 0.2), fg: of(0.22, 0.04), hot: of(0.42, 0.12) }
}

async function pixels(url: string) {
  const img = new Image()
  img.src = url
  await img.decode()
  const w = 64,
    h = 40,
    c = document.createElement('canvas')
  c.width = w
  c.height = h
  const x = c.getContext('2d', { willReadFrequently: true })!
  x.drawImage(img, 0, 0, w, h)
  return [x.getImageData(0, 0, w, h).data, w, h] as const
}
function work(p: Uint8ClampedArray, w: number, h: number, dim: number, tint?: string): Tone {
  const hues = new Array<number>(36).fill(0),
    behind = [0, 0, 0],
    all: Lab[] = []
  let n = 0,
    chroma = 0
  for (let i = 0; i < p.length; i += 4) {
    const c = lab(p[i]!, p[i + 1]!, p[i + 2]!),
      [L, a, b] = c,
      at = (i / 4) % w,
      row = Math.floor(i / 4 / w),
      plain = Math.hypot(a, b),
      strong = plain * L * L // a color hardly shows where it's dark
    hues[Math.floor(((Math.atan2(b, a) * 180) / Math.PI + 360) / 10) % 36]! += strong
    all.push(c)
    chroma += plain
    // Where the clock is.
    if (row >= 3 && row < 15 && at >= 18 && at < 46) {
      behind[0]! += L
      behind[1]! += a
      behind[2]! += b
      n++
    }
  }
  const light = (behind[0]! / n) * (1 - dim * 0.8) > 0.74
  if (tint) {
    const [r, g, b] = [1, 3, 5].map(i => parseInt(tint.slice(i, i + 2), 16)) as [number, number, number]
    return shades(lab(r, g, b), light)
  }
  if (chroma / (w * h) < 0.012) return shades([0.86, 0, 0], light)
  // The color there's most of, counting the ones right beside it, as it is where it's brightest.
  const share = (i: number) => [-2, -1, 0, 1, 2].reduce((sum, d) => sum + hues[(i + d + 36) % 36]!, 0),
    main = hues.reduce((best, _, i) => (share(i) > share(best) ? i : best), 0) * 10 + 5,
    like = all.filter(c => Math.hypot(c[1], c[2]) > 0.02 && apart(hueOf(c), main) < 28).sort((a, b) => b[0] - a[0]),
    top = like.slice(0, Math.ceil(like.length / 3)),
    [l, a, b] = [0, 1, 2].map(i => top.reduce((sum, c) => sum + c[i]!, 0) / top.length) as Lab,
    // Kept light enough to read on, and never louder than the picture.
    strong = Math.hypot(a, b) || 1,
    fit = Math.min(0.12, strong) / strong
  return shades([Math.min(0.88, Math.max(0.78, l)), a * fit, b * fit], light)
}
/** Sets --auto and the widgets' --auto-bg, --auto-fg and --auto-hot once they're known. */
export function matchTone(image: string, dim: number, tint?: string) {
  const url = image.slice(4, -1),
    key = url + dim
  latest = key
  if (!known.has(key))
    known.set(
      key,
      pixels(url).then(([p, w, h]) => work(p, w, h, dim, tint)),
    )
  known.get(key)!.then(
    c => {
      if (latest !== key) return
      const { style } = document.documentElement
      style.setProperty('--auto', c.clock)
      style.setProperty('--auto-bg', c.bg)
      style.setProperty('--auto-fg', c.fg)
      style.setProperty('--auto-hot', c.hot)
    },
    () => known.delete(key),
  )
}
