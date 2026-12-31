// Where the planets are, and what's coming up in the sky.

import { timeOf } from './bits'
import { covered, meteors, moonUp, type Spot } from './seen'

const rad = Math.PI / 180,
  day = 86400000
const wrap = (d: number) => ((d % 360) + 360) % 360
/** From -180 to 180. */
const near = (d: number) => wrap(d + 180) - 180

/** Size of the orbit, how far from round, tilt, mean longitude, longitude of perihelion and of the ascending node, for 2000,
 * then how much each changes in a century. From E. M. Standish, JPL: good to a fraction of a degree from 1800 to 2050. */
const orbits: [string, number[], number[]][] = [
  [
    'Mercury',
    [0.38709927, 0.20563593, 7.00497902, 252.2503235, 77.45779628, 48.33076593],
    [0.00000037, 0.00001906, -0.00594749, 149472.67411175, 0.16047689, -0.12534081],
  ],
  [
    'Venus',
    [0.72333566, 0.00677672, 3.39467605, 181.9790995, 131.60246718, 76.67984255],
    [0.0000039, -0.00004107, -0.0007889, 58517.81538729, 0.00268329, -0.27769418],
  ],
  ['Earth', [1.00000261, 0.01671123, -0.00001531, 100.46457166, 102.93768193, 0], [0.00000562, -0.00004392, -0.01294668, 35999.37244981, 0.32327364, 0]],
  [
    'Mars',
    [1.52371034, 0.0933941, 1.84969142, -4.55343205, -23.94362959, 49.55953891],
    [0.00001847, 0.00007882, -0.00813131, 19140.30268499, 0.44441088, -0.29257343],
  ],
  [
    'Jupiter',
    [5.202887, 0.04838624, 1.30439695, 34.39644051, 14.72847983, 100.47390909],
    [-0.00011607, -0.00013253, -0.00183714, 3034.74612775, 0.21252668, 0.20469106],
  ],
  [
    'Saturn',
    [9.53667594, 0.05386179, 2.48599187, 49.95424423, 92.59887831, 113.66242448],
    [-0.0012506, -0.00050991, 0.00193609, 1222.49362201, -0.41897216, -0.28867794],
  ],
  [
    'Uranus',
    [19.18916464, 0.04725744, 0.77263783, 313.23810451, 170.9542763, 74.01692503],
    [-0.00196176, -0.00004397, -0.00242939, 428.48202785, 0.40805281, 0.04240589],
  ],
  [
    'Neptune',
    [30.06992276, 0.00859048, 1.77004347, -55.12002969, 44.96476227, 131.78422574],
    [0.00026291, 0.00005105, 0.00035372, 218.45945325, -0.32241464, -0.00508664],
  ],
]
export const planets = orbits.map(o => o[0])
const centuries = (t: number) => (t / day + 2440587.5 - 2451545) / 36525

/** From the sun, in astronomical units: x and y in the plane of Earth's orbit, z above it. */
function place(name: string, t: number): [number, number, number] {
  const [, at, change] = orbits.find(o => o[0] === name)!,
    T = centuries(t),
    [a, e, tilt, mean, peri, node] = at.map((v, i) => v + change[i]! * T) as [number, number, number, number, number, number],
    M = near(mean - peri) * rad
  let E = M + e * Math.sin(M)
  for (let i = 0; i < 6; i++) E -= (E - e * Math.sin(E) - M) / (1 - e * Math.cos(E))
  const x = a * (Math.cos(E) - e),
    y = a * Math.sqrt(1 - e * e) * Math.sin(E),
    w = (peri - node) * rad,
    o = node * rad,
    i = tilt * rad,
    [cw, sw, co, so, ci, si] = [Math.cos(w), Math.sin(w), Math.cos(o), Math.sin(o), Math.cos(i), Math.sin(i)]
  return [(cw * co - sw * so * ci) * x + (-sw * co - cw * so * ci) * y, (cw * so + sw * co * ci) * x + (-sw * so + cw * co * ci) * y, sw * si * x + cw * si * y]
}
/** The direction from the sun, in degrees counterclockwise seen from above. */
export const bearing = (name: string, t: number) => {
  const [x, y] = place(name, t)
  return wrap(Math.atan2(y, x) / rad)
}
const sunAt = (t: number) => wrap(bearing('Earth', t) + 180)
/** How far a planet is from the sun in the sky: to the east of it, so out in the evening, when above 0. */
export function apart(name: string, t: number) {
  const [x, y] = place(name, t),
    [ex, ey] = place('Earth', t)
  return near(Math.atan2(y - ey, x - ex) / rad - sunAt(t))
}
/** How far away it is, in astronomical units. */
export const away = (name: string, t: number) => {
  const p = place(name, t),
    e = place('Earth', t)
  return Math.hypot(p[0] - e[0], p[1] - e[1], p[2] - e[2])
}
/** When to look for the planets that can be seen without a telescope. */
export function sights(t: number) {
  return ['Mercury', 'Venus', 'Mars', 'Jupiter', 'Saturn'].map(name => {
    const d = apart(name, t),
      far = Math.abs(d)
    return { name, when: far < (name === 'Venus' ? 10 : 15) ? 'Too close to the sun' : far > 150 ? 'All night' : d > 0 ? 'Evening' : 'Morning' }
  })
}

/** The first time after `from` that `f` crosses 0 going up, looking a step at a time. */
function crossing(f: (t: number) => number, from: number, step: number, tries: number) {
  let a = from,
    fa = f(a)
  for (let i = 0; i < tries; i++) {
    let b = a + step
    const fb = f(b)
    if (fa < 0 && fb >= 0 && fb - fa < 180) {
      for (let k = 0; k < 40; k++) {
        const m = (a + b) / 2
        if (f(m) < 0) a = m
        else b = m
      }
      return b
    }
    a = b
    fa = fb
  }
  return undefined
}
/** When the sun reaches a longitude. Seasons are counted from the equinox of the date, meteor showers from that of 2000. */
const sunReaches = (deg: number, from: number, ofDate = false) =>
  crossing(t => near(sunAt(t) - 0.0057 + (ofDate ? 1.39697 * centuries(t) : 0) - deg), from, 5 * day, 75)

// Name, where the sun is at the peak, how many an hour under a dark sky, and the point they come from. From the International Meteor Organization.
const showers: [string, number, number, number, number][] = [
  ['Quadrantids', 283.15, 80, 230, 49],
  ['Lyrids', 32.32, 18, 271, 34],
  ['Eta Aquariids', 45.5, 50, 338, -1],
  ['Perseids', 140, 100, 48, 58],
  ['Orionids', 208, 20, 95, 16],
  ['Leonids', 235.27, 15, 152, 22],
  ['Geminids', 262.2, 150, 112, 33],
  ['Ursids', 270.7, 10, 217, 76],
]
// To 2040, from NASA: the moment, what kind, and where it's seen.
const eclipses = `2026-08-12T17:47|Total solar|Arctic, Greenland, Iceland, Spain
2026-08-28T04:14|Partial lunar|Americas, Europe, Africa
2027-02-06T16:01|Annular solar|Chile, Argentina
2027-08-02T10:08|Total solar|Spain, North Africa, Saudi Arabia, Yemen
2028-01-12T04:14|Partial lunar|Americas, Europe, Africa
2028-01-26T15:09|Annular solar|Ecuador, Peru, Brazil, Spain, Portugal
2028-07-06T18:21|Partial lunar|Europe, Africa, Asia, Australia
2028-07-22T02:57|Total solar|Australia, New Zealand
2028-12-31T16:53|Total lunar|Europe, Africa, Asia, Australia, Pacific
2029-01-14T17:14|Partial solar|North and Central America
2029-06-12T04:06|Partial solar|Arctic, Scandinavia, Alaska, Canada
2029-06-26T03:23|Total lunar|Americas, Europe, Africa, Middle East
2029-07-11T15:37|Partial solar|Chile, Argentina
2029-12-05T15:04|Partial solar|Argentina, Chile, Antarctica
2029-12-20T22:43|Total lunar|Americas, Europe, Africa, Asia
2030-06-01T06:29|Annular solar|North Africa, Greece, Turkey, Russia, Japan
2030-06-15T18:35|Partial lunar|Europe, Africa, Asia, Australia
2030-11-25T06:52|Total solar|Botswana, South Africa, Australia
2031-05-21T07:16|Annular solar|Southern Africa, India, Malaysia, Indonesia
2031-11-14T21:08|Hybrid solar|Pacific, Panama
2032-04-25T15:15|Total lunar|East Africa, Asia, Australia, Pacific
2032-05-09T13:27|Annular solar|South Atlantic
2032-10-18T19:04|Total lunar|Africa, Europe, Asia, Australia
2032-11-03T05:34|Partial solar|Asia
2033-03-30T18:03|Total solar|Russia, Alaska
2033-04-14T19:14|Total lunar|Europe, Africa, Asia, Australia
2033-09-23T13:55|Partial solar|South America, Antarctica
2033-10-08T10:56|Total lunar|Asia, Australia, Pacific, Americas
2034-03-20T10:19|Total solar|Nigeria to Egypt, Iran, Pakistan, India, China
2034-09-12T16:19|Annular solar|Chile, Bolivia, Argentina, Brazil
2034-09-28T02:48|Partial lunar|Americas, Europe, Africa
2035-03-09T23:06|Annular solar|New Zealand, Pacific
2035-08-19T01:12|Partial lunar|Americas, Europe, Africa, Middle East
2035-09-02T01:57|Total solar|China, Korea, Japan, Pacific
2036-02-11T22:13|Total lunar|Americas, Europe, Africa, Asia
2036-02-27T04:47|Partial solar|Antarctica, Australia, New Zealand
2036-07-23T10:32|Partial solar|South Atlantic
2036-08-07T02:53|Total lunar|Americas, Europe, Africa, West Asia
2036-08-21T17:26|Partial solar|Alaska, Canada, Western Europe
2037-01-16T09:49|Partial solar|North Africa, Europe, Middle East
2037-01-31T14:02|Total lunar|Eastern Europe, Asia, Australia, Pacific
2037-07-13T02:41|Total solar|Australia, New Zealand
2037-07-27T04:10|Partial lunar|Americas, Europe, Africa
2038-01-05T13:47|Annular solar|Cuba, West Africa, Egypt
2038-07-02T13:33|Annular solar|Colombia, Venezuela, North Africa, Kenya
2038-12-26T01:00|Total solar|Australia, New Zealand
2039-06-06T18:54|Partial lunar|Europe, Africa, Asia, Australia
2039-06-21T17:13|Annular solar|Alaska, Canada, Scandinavia, Russia
2039-11-30T16:56|Partial lunar|Europe, Africa, Asia, Australia, Pacific
2039-12-15T16:24|Total solar|Antarctica
2040-05-11T03:43|Partial solar|Australia, New Zealand, Antarctica
2040-05-26T11:46|Total lunar|East Asia, Australia, Pacific, Americas
2040-11-04T19:09|Partial solar|North and Central America
2040-11-18T19:05|Total lunar|Americas, Europe, Africa, Asia, Australia`
  .split('\n')
  .map(l => l.split('|') as [string, string, string])

export type EventKind = 'eclipse' | 'meteor' | 'planet' | 'season' | 'moon'
export interface SkyEvent {
  kind: EventKind
  at: number
  name: string
  detail: string
  /** It can be seen from where they are, as far as that's known. */
  seen: boolean
}
let kept: { key: string; list: SkyEvent[] } | undefined
/** It's good to a few percent, so it doesn't say more than that. */
const share = (x: number) =>
  x > 0.9999 ? 'Fully covered' : x < 0.05 ? 'Barely covered' : `About ${x > 0.95 ? Math.min(99, Math.round(x * 100)) : Math.round(x * 20) * 5}% covered`
/** The next year of them, soonest first, from the start of today. `fulls` are the full moons. With a place, they say what it's like there. */
export function events(from: number, fulls: number[], litAt: (t: number) => number, south: boolean, spot?: Spot): SkyEvent[] {
  const key = [from, south, spot?.lat, spot?.lon].join()
  if (kept?.key === key) return kept.list
  const list: SkyEvent[] = [],
    end = from + 366 * day
  const add = (kind: EventKind, at: number | undefined, name: string, detail: string, seen = true) =>
    at !== undefined && at >= from && at < end && list.push({ kind, at, name, detail, seen })
  for (const [when, what, where] of eclipses) {
    const at = Date.parse(when + 'Z'),
      name = what + ' eclipse'
    if (at < from || at >= end) continue
    if (!spot) add('eclipse', at, name, where)
    else if (what.endsWith('solar')) {
      const here = covered(spot, at)
      // What it is for the world isn't always what it is there.
      if (here && here.share > 0.005)
        add(
          'eclipse',
          here.at,
          here.share > 0.9999 ? 'Total solar eclipse' : what.startsWith('Partial') ? name : 'Solar eclipse',
          `${share(here.share)} at ${timeOf(new Date(here.at))}`,
        )
      else add('eclipse', at, name, where, false)
    } else {
      const up = moonUp(spot, at)
      add('eclipse', at, name, up === 'peak' ? `Peaks at ${timeOf(new Date(at))}` : up ? 'Partly visible, low in the sky' : where, !!up)
    }
  }
  for (const [name, deg, rate, ra, dec] of showers) {
    const at = sunReaches(deg, from - 2 * day)
    if (!at) continue
    const moon = litAt(at) > 0.6 ? ', bright moon' : '',
      here = spot && meteors(spot, at, ra, dec)
    if (here) {
      const n = rate * Math.sin(here.high * rad)
      add(
        'meteor',
        here.at,
        name,
        `About ${n < 10 ? Math.max(1, Math.round(n)) : Math.round(n / 5) * 5} meteors an hour, best around ${timeOf(new Date(here.at)).replace(' ', '\u00a0')}${moon}`,
      )
    } else add('meteor', at, name, `Up to ${rate} meteors an hour${moon}`, !spot)
  }
  ;['March equinox', 'June solstice', 'September equinox', 'December solstice'].forEach((name, i) =>
    add('season', sunReaches(i * 90, from - 2 * day, true), `First day of ${['spring', 'summer', 'fall', 'winter'][(i + (south ? 2 : 0)) % 4]}`, name),
  )
  for (const name of ['Mars', 'Jupiter', 'Saturn'])
    add(
      'planet',
      crossing(t => near(180 - apart(name, t)), from, 4 * day, 95),
      `${name} at its brightest`,
      'Visible all night',
    )
  for (const at of fulls) add('moon', at, 'Full moon', '')
  kept = { key, list: list.sort((a, b) => a.at - b.at) }
  return kept.list
}
