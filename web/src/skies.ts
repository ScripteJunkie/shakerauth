import { dots } from './art'
import { moonAt } from './luna'
import { bearing, type SkyEvent, events, planets, sights } from './astro'
import { beside, changed, dayKey, firstDay, midnight, narrow, timeOf, deg, head, hourName, live, plain, rainfall, round, speed, times } from './bits'
import type { Spot } from './seen'
import { state } from './state'
import type { Forecast, Widget } from './types'
import { Html, html, ic } from './ui'

type Sky = 'sun' | 'moon' | 'cloudSun' | 'cloudMoon' | 'cloud' | 'fog' | 'drizzle' | 'rain' | 'snow' | 'storm'
/** The picture and name for a WMO weather code. */
export const sky = (code: number, day = true): [Sky, string] =>
  code === 0
    ? [day ? 'sun' : 'moon', 'Clear']
    : code < 3
      ? [day ? 'cloudSun' : 'cloudMoon', 'Partly cloudy']
      : code === 3
        ? ['cloud', 'Cloudy']
        : code < 50
          ? ['fog', 'Fog']
          : code < 60
            ? ['drizzle', 'Drizzle']
            : code < 70 || (code >= 80 && code < 85)
              ? ['rain', 'Rain']
              : code < 90
                ? ['snow', 'Snow']
                : ['storm', 'Thunderstorm']

/** Where this device is, once it's allowed to say. Asked for only in the editor, never by just opening the page. */
let here: { lat: number; lon: number } | null = null,
  looked = false
export const locate = () =>
  new Promise<{ lat: number; lon: number }>((ok, no) =>
    navigator.geolocation
      ? navigator.geolocation.getCurrentPosition(
          p => {
            // About a kilometer is close enough, and says less.
            here = { lat: Math.round(p.coords.latitude * 100) / 100, lon: Math.round(p.coords.longitude * 100) / 100 }
            ok(here)
          },
          e =>
            no(
              new Error(
                e.code === 1
                  ? 'Location is blocked for this site. Allow it in your browser, or search for a city.'
                  : "Couldn't find your location. Search for a city instead.",
              ),
            ),
          { maximumAge: 600000, timeout: 10000 },
        )
      : no(new Error("This browser can't share its location. Search for a city instead.")),
  )
function follow() {
  if (looked) return
  looked = true
  navigator.permissions
    ?.query({ name: 'geolocation' })
    .then(p => (p.state === 'granted' ? locate().then(changed) : undefined))
    .catch(() => {})
}

/** Made up, for the preview before a location is chosen. */
const example = (): Forecast => ({
  now: 18,
  code: 2,
  day: true,
  days: [
    [2, 21, 12],
    [0, 23, 13],
    [61, 17, 11],
    [3, 18, 10],
    [0, 22, 12],
  ].map(([code, high, low], i) => ({
    date: new Date(Date.now() + i * 86400000).toISOString().slice(0, 10),
    code: code!,
    high: high!,
    low: low!,
    chance: 0,
    rain: 0,
    uv: 0,
  })),
  hours: times(24, i => {
    const hour = (new Date().getHours() + i) % 24
    return {
      hour,
      temp: 16.5 - 4.5 * Math.cos(((hour - 3) / 12) * Math.PI),
      chance: Math.max(0, Math.round(70 * Math.sin((i - 5) / 4))),
      rain: i > 5 && i < 17 ? 0.4 : 0,
      code: 2,
      day: true,
    }
  }),
  offset: -new Date().getTimezoneOffset() * 60,
  zone: '',
  sunrise: '2026-01-01T06:12',
  sunset: '2026-01-01T19:48',
  wind: 19,
  gusts: 31,
  from: 225,
  feels: 18,
  humid: 60,
  near: '',
})

export const minutes = (iso: string) => Number(iso.slice(11, 13)) * 60 + Number(iso.slice(14, 16))
export const clockAt = (min: number) => timeOf(new Date(2023, 0, 1, 0, Math.round(min)))
const every = (hours: Forecast['hours'], n: number) =>
  html`<div class="axis">${times(4, i => html`<span>${hours[i * n] && hourName(hours[i * n]!.hour)}</span>`)}</div>`

/** The sky's colors through a day: night, dawn, day, golden hour, dusk, and night again. `at` places a minute. */
export const daylight = (up: number, down: number, p: (minute: number) => string) =>
  `#0a1030 ${p(up - 100)},#6b3a8f ${p(up - 35)},#ff9d5c ${p(up + 15)},#ffe0a3 ${p(up + 60)},#a9d4ff ${p(up + 130)},#dcefff ${p((up + down) / 2)},#a9d4ff ${p(down - 130)},#ffd890 ${p(down - 60)},#ff8a4a ${p(down - 5)},#7a3796 ${p(down + 40)},#0a1030 ${p(down + 100)}`

const zoneName = (zone?: string) => {
  try {
    return new Intl.DateTimeFormat('en', { timeZone: zone }).resolvedOptions().timeZone
  } catch {
    return ''
  }
}
/** The sky as a ring with midnight at the bottom, when a weather widget on the launcher knows the sun's times in that zone. */
export function skyRing(zone?: string) {
  const want = zoneName(zone || undefined)
  for (const { widget: w } of state.me?.layout ?? []) {
    if (w?.kind !== 'weather' || !w.place) continue
    const f = forecastFor(w).got
    if (!f?.sunrise || !f.sunset || !f.zone || zoneName(f.zone) !== want) continue
    const up = minutes(f.sunrise),
      down = minutes(f.sunset)
    // Near the poles the sun may not rise or set at all.
    if (down > up) return `conic-gradient(from 180deg,${daylight(up, down, m => (m / 4).toFixed(1) + 'deg')})`
  }
  return ''
}

/** Where the sky is seen from: the widget's own place, or a weather widget's that's here or in the same time zone. */
export function spotOf(own?: Widget): Spot | undefined {
  const at = (w: Widget): Spot => ({ name: placeOf(w), lat: ((w.here && here) || w).lat ?? 0, lon: ((w.here && here) || w).lon ?? 0 })
  if (own?.place) return at(own)
  const mine = zoneName()
  for (const { widget: w } of state.me?.layout ?? []) {
    if (w?.kind !== 'weather' || !w.place) continue
    const zone = forecastFor(w).got?.zone
    if (w.here || (zone && zoneName(zone) === mine)) return at(w)
  }
  return undefined
}
/** Whether that's south of the equator. Without a place, going by the clock. */
export function isSouth(own?: Widget) {
  const spot = spotOf(own)
  if (spot) return spot.lat < 0
  const mine = zoneName(),
    y = new Date().getFullYear(),
    jan = -new Date(y, 0, 1).getTimezoneOffset(),
    jul = -new Date(y, 6, 1).getTimezoneOffset()
  // Where the clocks change, they're ahead in summer.
  if (jan !== jul) return jan > jul
  return /^(Australia|Antarctica)\/|Johannesburg|Harare|Maputo|Lusaka|Windhoek|Gaborone|Maseru|Mbabane|Luanda|Lubumbashi|Kinshasa|Blantyre|Bujumbura|Kigali|Dar_es_Salaam|Nairobi|Antananarivo|Mauritius|Reunion|Sao_Paulo|Bahia|Recife|Fortaleza|Belem|Manaus|Cuiaba|Campo_Grande|Porto_Velho|Rio_Branco|Argentina|Buenos_Aires|Montevideo|La_Paz|Lima|Guayaquil|Asuncion|Jakarta|Makassar|Jayapura|Dili|Port_Moresby|Guadalcanal|Efate|Fiji|Noumea|Tongatapu|Apia|Tahiti|Rarotonga/.test(
    mine,
  )
}

function hourly(f: Forecast, place: string) {
  const t = f.hours.map(h => h.temp),
    low = Math.min(...t),
    span = Math.max(1, Math.max(...t) - low),
    at = t.map((v, i) => [(i / (t.length - 1)) * 200, 88 - ((v - low) / span) * 76] as const)
  let line = `M${at[0]?.join(' ')}`
  for (let i = 1; i < at.length; i++) {
    const [x0, y0] = at[i - 1]!,
      [x, y] = at[i]!,
      third = (x - x0) / 3,
      // As steep at each hour as the line from the one before it to the one after.
      steep = (k: number) => (at[Math.min(k + 1, at.length - 1)]![1] - at[Math.max(k - 1, 0)]![1]) / (k > 0 && k < at.length - 1 ? 6 : 3)
    line += `C${(x0 + third).toFixed(1)} ${(y0 + steep(i - 1)).toFixed(1)} ${(x - third).toFixed(1)} ${(y - steep(i)).toFixed(1)} ${x.toFixed(1)} ${y.toFixed(1)}`
  }
  return html`<div class="top"><span class="big">${deg(f.now)}</span><span class="m right"><b>${place}</b>${deg(low + span)} / ${deg(low)}</span></div>
    <svg class="curve" viewBox="0 0 200 100" preserveAspectRatio="none" aria-hidden="true"><path class="under" d="${line}V100H0Z"/><path class="line" d="${line}"/></svg>${every(f.hours, 6)}`
}
function rain(f: Forecast, small: boolean) {
  const wet = f.hours.find(h => h.chance >= 40),
    total = f.hours.reduce((n, h) => n + h.rain, 0),
    title = !wet ? 'No rain today' : wet === f.hours[0] ? 'Rain now' : `Rain at ${hourName(wet.hour)}`
  return html`${head(html`${ic('drop')}${title}`, total > 0 && !small ? rainfall(total) : '')}
    <div class="wetness">${f.hours.map(h => html`<i class="${h.chance < 40 && 'few'}" style="height:${Math.max(7, h.chance)}%"></i>`)}</div>${every(f.hours, 6)}`
}
function sun(f: Forecast) {
  const now = new Date(Date.now() + f.offset * 1000),
    m = now.getUTCHours() * 60 + now.getUTCMinutes(),
    up = minutes(f.sunrise),
    down = minutes(f.sunset),
    [name, to] = m < up ? ['Sunrise', up] : m < down ? ['Sunset', down] : ['Sunrise', up + 1440],
    left = to - m,
    p = (x: number) => ((x / 1440) * 100).toFixed(1) + '%',
    bands = `linear-gradient(90deg,${daylight(up, down, p)})`
  return html`${head(html`${ic(name === 'Sunset' ? 'set' : 'rise')}${name}`, left < 60 ? `in ${left} min` : `in ${Math.round(left / 60)} hr`)}
    <div class="light" style="background:${bands}"><i style="left:${p(m)}"></i></div>
    <div class="top low"><b>${clockAt(up)}</b><b>${clockAt(down)}</b></div>`
}
function wind(f: Forecast, w: Widget) {
  const [now, unit] = speed(f.wind),
    [gusts] = speed(f.gusts),
    from = ['N', 'NE', 'E', 'SE', 'S', 'SW', 'W', 'NW'][Math.round(f.from / 45) % 8]
  const face = round(
    html`${times(72, i => html`<path class="${i % 18 ? 'min' : 'five'}" d="M50 4V${i % 18 ? 10 : 12}" transform="rotate(${i * 5} 50 50)"/>`)}${['N', 'E', 'S', 'W'].map((c, i) => html`<text x="${50 + [0, 30.5, 0, -30.5][i]!}" y="${52.7 + [-30.5, 0, 30.5, 0][i]!}" class="${!i && 'hot'}">${c}</text>`)}
      <g transform="rotate(${f.from + 180} 50 50)"><path class="gale" d="M50 97V69M50 30V6M43.5 14L50 5L56.5 14"/></g><text class="mid" x="50" y="${w.size === 'small' ? 53 : 56}">${now}</text>${w.size === 'small' && html`<text x="50" y="62" class="dim">${unit}</text>`}`,
    `Wind ${now} ${unit} from ${from}`,
  )
  if (w.size === 'small') return face
  return beside(
    face,
    html`<b class="t">Wind</b>`,
    html`<div class="huge">${now}<small>${unit}</small></div>`,
    html`<span class="m">From ${from}, gusts ${gusts}</span>`,
  )
}

export function forecastFor(w: Widget) {
  if (w.here) follow()
  const at = (w.here && here) || w
  return live<Forecast>(`/api/weather?lat=${at.lat ?? 0}&lon=${at.lon ?? 0}`, 15)
}

/** Where a widget's weather is. One that follows the device is named after the town it's in by now. */
export const placeOf = (w: Widget) => (w.here && forecastFor(w).got?.near) || w.place!

/** `mood` colors the background. */
export function weather(w: Widget): [Html, string] {
  const { got, failed } = w.place ? forecastFor(w) : { got: example(), failed: false },
    place = w.place ? placeOf(w) : 'Your city'
  if (!got) return [plain(place, failed ? "Couldn't load weather" : 'Loading'), 'cloudy']
  if (w.style && w.style !== 'simple' && !got.hours?.length) return [plain(place, 'No forecast'), 'cloudy']
  if (w.style === 'hours') return [hourly(got, place), 'deep']
  if (w.style === 'rain') return [rain(got, w.size === 'small'), 'deep']
  if (w.style === 'sun') return [sun(got), 'black']
  if (w.style === 'wind') return [wind(got, w), 'black']
  const [art, name] = sky(got.code, got.day),
    today = got.days[0],
    next = got.days.slice(1, 5),
    day = (d: string) => new Date(d + 'T12:00').toLocaleDateString([], { weekday: 'short' }),
    range = today ? `${deg(today.high)} / ${deg(today.low)}` : ''
  if (w.style === 'simple')
    return [
      html`<div class="now ${got.day ? 'lit' : 'unlit'}"><b class="t cut">${ic(art)}${name}</b><div class="huge">${deg(got.now)}</div><b class="t cut">${place}</b></div>${
        w.size === 'medium' &&
        html`<div class="rows">${next.map(d => html`<div><b>${day(d.date)}</b>${ic(sky(d.code)[0])}<span class="m">${deg(d.low)}</span><span>${deg(d.high)}</span></div>`)}</div>`
      }`,
      'black',
    ]
  const mood = !got.day
    ? 'night'
    : art === 'sun' || art === 'cloudSun'
      ? 'clear'
      : art === 'rain' || art === 'storm' || art === 'drizzle'
        ? 'wet'
        : art === 'snow'
          ? 'cold'
          : 'cloudy'
  const top = html`<div class="cut"><b>${place}</b></div><div class="top temp"><span class="big">${deg(got.now)}</span><span class="m right">${name}<br>${range}</span></div>`
  if (w.size === 'small')
    return [html`${top}${dots(art)}<div class="four">${next.map(d => html`<span><small>${day(d.date)}</small>${deg(d.high)}</span>`)}</div>`, mood]
  const low = Math.min(...next.map(d => d.low)),
    span = Math.max(1, Math.max(...next.map(d => d.high)) - low)
  return [
    html`<div class="col">${top}${dots(art)}</div><div class="rows">${next.map(d => html`<div><b>${day(d.date)}</b>${ic(sky(d.code)[0])}<span class="m">${deg(d.low)}</span><span class="range"><i style="left:${((d.low - low) / span) * 100}%;right:${100 - ((d.high - low) / span) * 100}%"></i></span><span>${deg(d.high)}</span></div>`)}</div>`,
    mood,
  ]
}

const month = 29.530588853
/** When the moon reaches a quarter, for `k` moons since the first new moon of 2000: 0 new, .25 first quarter, .5 full, .75 last.
 * From Meeus, Astronomical Algorithms, chapter 49, with the terms that matter to within a few minutes. */
export function quarter(k: number) {
  const T = k / 1236.85,
    rad = Math.PI / 180,
    s = (x: number) => Math.sin(x),
    q = Math.round((k - Math.floor(k)) * 4) % 4,
    e = 1 - 0.002516 * T,
    M = (2.5534 + 29.1053567 * k) * rad,
    N = (201.5643 + 385.81693528 * k + 0.0107582 * T * T) * rad,
    F = (160.7108 + 390.67050284 * k - 0.0016118 * T * T) * rad,
    O = (124.7746 - 1.56375588 * k) * rad
  let t = 2451550.09766 + 29.530588861 * k + 0.00015437 * T * T
  if (q % 2 === 0) {
    const f = q === 2
    t += (f ? -0.40614 : -0.4072) * s(N) + (f ? 0.17302 : 0.17241) * e * s(M) + (f ? 0.01614 : 0.01608) * s(2 * N) + (f ? 0.01043 : 0.01039) * s(2 * F)
    t +=
      (f ? 0.00734 : 0.00739) * e * s(N - M) -
      (f ? 0.00515 : 0.00514) * e * s(N + M) +
      0.00208 * e * e * s(2 * M) -
      0.00111 * s(N - 2 * F) -
      0.00057 * s(N + 2 * F)
    t += 0.00056 * e * s(2 * N + M) - 0.00042 * s(3 * N) + 0.00042 * e * s(M + 2 * F) + 0.00038 * e * s(M - 2 * F) - 0.00024 * e * s(2 * N - M) - 0.00017 * s(O)
  } else {
    t +=
      -0.62801 * s(N) +
      0.17172 * e * s(M) -
      0.01183 * e * s(N + M) +
      0.00862 * s(2 * N) +
      0.00804 * s(2 * F) +
      0.00454 * e * s(N - M) +
      0.00204 * e * e * s(2 * M)
    t +=
      -0.0018 * s(N - 2 * F) - 0.0007 * s(N + 2 * F) - 0.0004 * s(3 * N) - 0.00034 * e * s(2 * N - M) + 0.00032 * e * s(M + 2 * F) + 0.00032 * e * s(M - 2 * F)
    const W = 0.00306 - 0.00038 * e * Math.cos(M) + 0.00026 * Math.cos(N) - 0.00002 * Math.cos(N - M) + 0.00002 * Math.cos(N + M) + 0.00002 * Math.cos(2 * F)
    t += q === 1 ? W : -W
  }
  return new Date((t - 2440587.5) * 86400000 - 69000) // 69 s from the astronomers' clock to ours
}
/** How far through its month the moon is, from one new moon to the next. */
export function phase(t: number) {
  // Between the quarters before and after, since they aren't evenly spaced.
  let k = Math.floor(((t / 86400000 + 2440587.5 - 2451550.1) / month) * 4) / 4 + 0.25
  while (quarter(k).getTime() > t) k -= 0.25
  const from = quarter(k).getTime(),
    to = quarter(k + 0.25).getTime()
  return k - Math.floor(k) + (0.25 * (t - from)) / (to - from)
}
export { moonAt } from './luna'
export const litAt = (t: number) => (1 - Math.cos(phase(t) * 2 * Math.PI)) / 2
/** The quarter moons after a time: 0 new, 1 first quarter, 2 full, 3 last quarter. */
export function quarters(from: number, n: number) {
  const start = Math.floor(((from / 86400000 + 2440587.5 - 2451550.1) / month) * 4) / 4 - 0.25
  return times(n + 3, i => start + i * 0.25)
    .map(k => ({ q: Math.round((k - Math.floor(k)) * 4) % 4, at: quarter(k).getTime() }))
    .filter(x => x.at > from)
    .slice(0, n)
}
export const quarterNames = ['New moon', 'First quarter', 'Full moon', 'Last quarter']
/** What's coming up in the sky, from today on. */
export function skyEvents(w: Widget) {
  const from = midnight().getTime()
  return events(
    from,
    quarters(from, 56)
      .filter(x => x.q === 2)
      .map(x => x.at),
    litAt,
    isSouth(w),
    spotOf(w),
  )
}
export const phaseName = (p: number) =>
  // A quarter lasts about a day, and what's between two of them has a name of its own.
  Math.abs(p * 4 - Math.round(p * 4)) < 0.07
    ? quarterNames[Math.round(p * 4) % 4]!
    : ['Waxing crescent', 'Waxing gibbous', 'Waning gibbous', 'Waning crescent'][Math.floor(p * 4)]!
/** A planet, with its night side away from where the light is: `x` and `y` from -1 to 1. */
export const globe = (name: string, x = -0.55, y = -0.6, more = '') =>
  html`<i class="pl p-${name.toLowerCase()}" title="${name}" style="--lx:${(50 + x * 42).toFixed(1)}%;--ly:${(50 + y * 42).toFixed(1)}%;${more}"></i>`
/** Scattered, most of them small and faint. */
const stars = times(70, i => {
  const at = (k: number) => {
    const n = Math.sin(i * 127.1 + k * 311.7) * 43758.5453
    return n - Math.floor(n)
  }
  return html`<circle cx="${(at(1) * 200).toFixed(1)}" cy="${(at(2) * 100).toFixed(1)}" r="${(0.12 + 0.3 * at(3) ** 5).toFixed(2)}" opacity="${(0.25 + 0.6 * at(4) ** 2).toFixed(2)}"/>`
})
const sizes = [2.7, 3.9, 4.1, 3.3, 7.6, 5.4, 4.9, 4.7]
/** The solar system seen from above and to the side, each planet in its real direction with the way it came behind it.
 * The distances are only in order, or most would be in the middle. */
export const orrery = (t: number) => {
  const at = planets.map((name, i) => ({ name, size: sizes[i]!, r: 18 + i * 10.9, a: (bearing(name, t) * Math.PI) / 180 })),
    spot = (r: number, a: number) => [100 + r * Math.cos(a), 50 - r * 0.42 * Math.sin(a)] as const,
    n = (v: number) => v.toFixed(2)
  const steps = 14,
    long = 1.7
  return html`<div class="orrery" role="img" aria-label="Where the planets are"><svg viewBox="0 0 200 100" aria-hidden="true">${stars}${at.map(
    ({ r, a }) =>
      html`<ellipse cx="100" cy="50" rx="${n(r)}" ry="${n(r * 0.42)}"/>${times(steps, k => {
        const [x, y] = spot(r, a - (long * (k + 1)) / steps),
          [x2, y2] = spot(r, a - (long * k) / steps)
        return html`<path d="M${n(x)} ${n(y)}A${n(r)} ${n(r * 0.42)} 0 0 0 ${n(x2)} ${n(y2)}" opacity="${n(0.75 * (1 - k / steps) ** 1.6)}"/>`
      })}`,
  )}</svg><i class="sol"></i>${at.map(({ name, size, r, a }) => {
    const [x, y] = spot(r, a),
      far = Math.hypot(Math.cos(a), Math.sin(a) * 0.42)
    // Those in front are a little bigger.
    return globe(
      name,
      (-Math.cos(a) / far) * 0.8,
      ((Math.sin(a) * 0.42) / far) * 0.8,
      `left:${n(x / 2)}%;top:${n(y)}%;width:${n(size * (1 - 0.16 * Math.sin(a)))}%;z-index:${Math.round(y)}`,
    )
  })}</div>`
}
/** A picture from static/sky, filling whatever it's put in. A wide one has something to see all the way to its edges, the others are on black. */
const picture = (name: string, wide = false) => html`<div class="skyart ${wide && 'wide'}" style="--pic:url(/sky/${name}.webp)"></div>`
/** A picture of what will happen. */
export function scene(e: SkyEvent): Html {
  const name = e.name.toLowerCase()
  if (e.kind === 'eclipse') {
    const how = /annular|partial/.exec(name)?.[0] ?? (name.startsWith('solar') ? 'partial' : 'total')
    return name.includes('lunar') ? picture('lunar-' + (how === 'partial' ? how : 'total')) : picture('solar-' + how)
  }
  // The same shower always has the same one.
  if (e.kind === 'meteor') return picture(`meteor-${([...name].reduce((n, c) => n + c.charCodeAt(0), 0) % 3) + 1}`, true)
  if (e.kind === 'planet') return picture(name.split(' ')[0]!)
  // The Earth from the side, with the pole towards the sun in June and away from it in December.
  if (e.kind === 'season') return picture(['march', 'june', 'september', 'december'][Math.floor(new Date(e.at).getMonth() / 3)]!)
  return picture('full', true)
}
/** Today, Tomorrow, or how many days. */
export const inDays = (t: number) => {
  const n = Math.round((midnight(new Date(t)).getTime() - midnight().getTime()) / 86400000)
  return n ? (n === 1 ? 'Tomorrow' : `In ${n} days`) : 'Today'
}
const shortDay = (t: number) => new Date(t).toLocaleDateString([], { month: 'short', day: 'numeric' })

export function moon(w: Widget): Html {
  const t = Date.now(),
    small = w.size === 'small'
  if (w.style === 'phases') {
    const now = new Date(),
      from = midnight(now, small ? 0 : -((now.getDay() - firstDay() + 7) % 7)),
      n = small ? 9 : 14
    return html`${head(small ? phaseName(phase(t)) : now.toLocaleDateString([], { month: 'long' }), small ? '' : phaseName(phase(t)))}<div class="lunes">${times(
      n,
      i => {
        const d = midnight(from, i)
        return html`<span class="${dayKey(d) === dayKey(now) && 'now'}">${moonAt(phase(d.getTime() + 43200000), isSouth(w), 96)}<small>${small ? d.getDate() : html`${i < 7 && html`<em>${narrow(d.getDay())}</em>`}${d.getDate()}`}</small></span>`
      },
    )}</div>`
  }
  if (w.style === 'planets') {
    if (!small) return orrery(t)
    // The best one to look for tonight.
    const seen = sights(t),
      best =
        ['All night', 'Evening', 'Morning'].flatMap(when =>
          ['Jupiter', 'Saturn', 'Venus', 'Mars', 'Mercury'].filter(n => seen.some(s => s.name === n && s.when === when)),
        )[0] ?? 'Jupiter'
    return html`<div class="next">${picture(best.toLowerCase())}<b class="evn">${best}</b><span class="m">${seen.find(s => s.name === best)!.when}</span></div>`
  }
  if (w.style === 'events') {
    const [next, ...later] = skyEvents(w)
        .filter(e => e.seen)
        .slice(0, 4),
      big = html`<div class="next">${scene(next!)}<b class="evn">${next!.name}</b><span class="m">${shortDay(next!.at)}<br>${inDays(next!.at)}</span></div>`
    if (small) return big
    return html`${big}<div class="evs">${later.map(e => html`<div>${scene(e)}<span><b>${e.name}</b><span class="m">${shortDay(e.at)}</span></span></div>`)}</div>`
  }
  const p = phase(t),
    name = phaseName(p),
    full = quarters(t, 4).find(x => x.q === 2)!.at,
    face = html`<div class="disc" role="img" aria-label="${name}">${moonAt(p, isSouth(w))}</div>`
  if (small) return face
  return beside(
    face,
    html`<b class="t">${name}</b>`,
    html`<div class="huge">${Math.round(litAt(t) * 100)}<small>%</small></div>`,
    html`<span class="m">Full moon ${shortDay(full)}</span>`,
  )
}
