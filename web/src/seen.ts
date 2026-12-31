// What can be seen in the sky from one place on Earth.

export interface Spot {
  name: string
  lat: number
  lon: number
}
type V = [number, number, number]
const rad = Math.PI / 180,
  minute = 60000
const sin = (d: number) => Math.sin(d * rad),
  cos = (d: number) => Math.cos(d * rad)
const dot = (a: V, b: V) => a[0] * b[0] + a[1] * b[1] + a[2] * b[2]
const len = (a: V) => Math.hypot(...a)
const degrees = (x: number) => Math.asin(Math.max(-1, Math.min(1, x))) / rad
/** Centuries since 2000, by the astronomers' clock. */
const ages = (t: number) => ((t + 69000) / 86400000 + 2440587.5 - 2451545) / 36525
const tilt = (T: number) => 23.4393 - 0.013 * T

/** From the ecliptic to the equator, in kilometers. */
function turned(lon: number, lat: number, far: number, T: number): V {
  const x = far * cos(lat) * cos(lon),
    y = far * cos(lat) * sin(lon),
    z = far * sin(lat),
    e = tilt(T)
  return [x, y * cos(e) - z * sin(e), y * sin(e) + z * cos(e)]
}
// Both from Meeus, Astronomical Algorithms, chapters 25 and 47, with the terms that matter to about a hundredth of a degree.
function sunAt(t: number): V {
  const T = ages(t),
    M = 357.52911 + 35999.05029 * T,
    C = (1.914602 - 0.004817 * T) * sin(M) + 0.019993 * sin(2 * M) + 0.000289 * sin(3 * M),
    e = 0.016708634 - 0.000042037 * T,
    far = (1.000001018 * (1 - e * e)) / (1 + e * cos(M + C))
  return turned(280.46646 + 36000.76983 * T + C - 0.00569, 0, far * 149597870.7, T)
}
// Multiples of D, M, M' and F, then millionths of a degree along the ecliptic, and meters of distance.
const along = `0 0 1 0 6288774 -20905355|2 0 -1 0 1274027 -3699111|2 0 0 0 658314 -2955968|0 0 2 0 213618 -569925|0 1 0 0 -185116 48888|0 0 0 2 -114332 -3149|2 0 -2 0 58793 246158|2 -1 -1 0 57066 -152138|2 0 1 0 53322 -170733|2 -1 0 0 45758 -204586|0 1 -1 0 -40923 -129620|1 0 0 0 -34720 108743|0 1 1 0 -30383 104755|2 0 0 -2 15327 10321|0 0 1 2 -12528 0|0 0 1 -2 10980 79661|4 0 -1 0 10675 -34782|0 0 3 0 10034 -23210|4 0 -2 0 8548 -21636|2 1 -1 0 -7888 24208|2 1 0 0 -6766 30824|1 0 -1 0 -5163 -8379|1 1 0 0 4987 -16675|2 -1 1 0 4036 -12831|2 0 2 0 3994 -10445|4 0 0 0 3861 -11650|2 0 -3 0 3665 14403`,
  // The same, then millionths of a degree above it.
  above = `0 0 0 1 5128122|0 0 1 1 280602|0 0 1 -1 277693|2 0 0 -1 173237|2 0 -1 1 55413|2 0 -1 -1 46271|2 0 0 1 32573|0 0 2 1 17198|2 0 1 -1 9266|0 0 2 -1 8822|2 -1 0 -1 8216|2 0 -2 -1 4324|2 0 1 1 4200|2 1 0 -1 -3359|2 -1 -1 1 2463|2 -1 0 1 2211|2 -1 -1 -1 2065`
const terms = (s: string) => s.split('|').map(l => l.split(' ').map(Number))
const alongs = terms(along),
  aboves = terms(above)
function moonAt(t: number): V {
  const T = ages(t),
    L = 218.3164477 + 481267.88123421 * T,
    D = 297.8501921 + 445267.1114034 * T,
    M = 357.5291092 + 35999.0502909 * T,
    N = 134.9633964 + 477198.8675055 * T,
    F = 93.272095 + 483202.0175233 * T,
    E = 1 - 0.002516 * T
  let l = 3958 * sin(119.75 + 131.849 * T) + 1962 * sin(L - F),
    b = -2235 * sin(L),
    r = 0
  for (const [d, m, n, f, x, y] of alongs as [number, number, number, number, number, number][]) {
    const a = d * D + m * M + n * N + f * F,
      k = m ? E : 1
    l += k * x * sin(a)
    r += k * y * cos(a)
  }
  for (const [d, m, n, f, x] of aboves as [number, number, number, number, number][]) b += (m ? E : 1) * x * sin(d * D + m * M + n * N + f * F)
  return turned(L + l / 1e6, b / 1e6, 385000.56 + r / 1000, T)
}
/** Which way is up there, and where it is from the middle of the Earth. */
function ground(s: Spot, t: number): { up: V; at: V } {
  const days = t / 86400000 + 2440587.5 - 2451545,
    turn = 280.46061837 + 360.98564736629 * days + s.lon,
    up: V = [cos(s.lat) * cos(turn), cos(s.lat) * sin(turn), sin(s.lat)],
    e2 = 0.00669438,
    n = 6378.137 / Math.sqrt(1 - e2 * sin(s.lat) ** 2)
  return { up, at: [n * up[0], n * up[1], n * (1 - e2) * up[2]] }
}
/** How high something is above the horizon, in degrees. */
function height(s: Spot, t: number, what: (t: number) => V) {
  const { up, at } = ground(s, t),
    p = what(t),
    v: V = [p[0] - at[0], p[1] - at[1], p[2] - at[2]]
  return degrees(dot(v, up) / len(v))
}

/** When a solar eclipse is deepest there and how much of the sun is covered, from 0 to 1. Nothing when it can't be seen. */
export function covered(s: Spot, peak: number): { at: number; share: number } | undefined {
  let best: { at: number; share: number } | undefined
  for (let t = peak - 240 * minute; t <= peak + 240 * minute; t += minute) {
    const { up, at } = ground(s, t),
      from = (p: V): V => [p[0] - at[0], p[1] - at[1], p[2] - at[2]],
      sun = from(sunAt(t)),
      moon = from(moonAt(t)),
      R = degrees(695700 / len(sun)),
      r = degrees(1737.4 / len(moon)),
      far = Math.acos(Math.min(1, dot(sun, moon) / len(sun) / len(moon))) / rad
    if (far >= R + r || degrees(dot(sun, up) / len(sun)) < -0.6) continue
    let share = Math.min(1, (r / R) ** 2)
    if (far > Math.abs(R - r)) {
      const a = Math.acos((far * far + r * r - R * R) / (2 * far * r)),
        b = Math.acos((far * far + R * R - r * r) / (2 * far * R)),
        lens = r * r * (a - Math.sin(2 * a) / 2) + R * R * (b - Math.sin(2 * b) / 2)
      share = lens / (Math.PI * R * R)
    }
    if (!best || share > best.share) best = { at: t, share }
  }
  return best
}
/** Whether the moon is up during a lunar eclipse: all along, or only for a part of it. */
export function moonUp(s: Spot, peak: number): 'peak' | 'part' | undefined {
  if (height(s, peak, moonAt) > 0) return 'peak'
  return [-80, -40, 40, 80].some(m => height(s, peak + m * minute, moonAt) > 0) ? 'part' : undefined
}
/** The best hour for meteors that seem to come from one point in the sky, and how high that point is. */
export function meteors(s: Spot, peak: number, ra: number, dec: number): { at: number; high: number } | undefined {
  const point = (): V => [cos(dec) * cos(ra) * 1e9, cos(dec) * sin(ra) * 1e9, sin(dec) * 1e9]
  let best: { at: number; high: number; off: number } | undefined
  // The night it peaks in, or the one nearest to it.
  for (let t = Math.floor(peak / (30 * minute)) * 30 * minute - 720 * minute, i = 0; i <= 48; i++, t += 30 * minute) {
    if (height(s, t, sunAt) > -12) continue
    const high = height(s, t, point)
    if (!best || high > best.high) best = { at: t, high, off: 0 }
  }
  return best && best.high > 8 ? { at: best.at, high: best.high } : undefined
}
