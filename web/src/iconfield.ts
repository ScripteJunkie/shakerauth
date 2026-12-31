import { api, attempt, said } from './api'
import { pen } from './appearance'
import { face, kind } from './icons'
import { state } from './state'
import type { Badge } from './types'
import { $, $$, Html, colors, html, ic, maybe, put, svg, toast } from './ui'

const popular = [
  'app-window',
  'terminal',
  'box',
  'database',
  'chart-line',
  'house',
  'play',
  'globe',
  'server',
  'cloud',
  'folder',
  'camera',
  'book-open',
  'headphones',
  'mail',
  'calendar',
]

/** Whether a logo is so light that it wouldn't show on a white tile. */
function pale(p: Uint8ClampedArray) {
  let light = 0,
    all = 0
  for (let i = 0; i < p.length; i += 4) {
    if (p[i + 3]! < 128) continue
    all++
    if (Math.min(p[i]!, p[i + 1]!, p[i + 2]!) > 225) light++
  }
  return all > 0 && light / all > 0.95
}

// Makes a 256px square PNG. Photos fill it; logos with see-through edges get a little room.
export async function squareImage(file: Blob): Promise<Blob> {
  const img = new Image(),
    url = URL.createObjectURL(file)
  try {
    img.src = url
    await img.decode()
  } catch {
    throw new Error("That file isn't an image this browser can open.")
  } finally {
    URL.revokeObjectURL(url)
  }
  const n = 256,
    w = img.naturalWidth || n,
    h = img.naturalHeight || n,
    c = document.createElement('canvas'),
    x = pen(c)
  c.width = c.height = n
  const place = (size: number) => {
    x.clearRect(0, 0, n, n)
    x.drawImage(img, (n - w * size) / 2, (n - h * size) / 2, w * size, h * size)
  }
  place(n / Math.min(w, h))
  const solid = (
    [
      [2, 2],
      [n - 3, 2],
      [2, n - 3],
      [n - 3, n - 3],
    ] as const
  ).every(([i, j]) => (x.getImageData(i, j, 1, 1).data[3] ?? 0) > 250)
  if (!solid) {
    place((n * 0.7) / Math.max(w, h))
    if (pale(x.getImageData(0, 0, n, n).data)) {
      x.globalCompositeOperation = 'destination-over'
      x.fillStyle = '#17171c'
      x.fillRect(0, 0, n, n)
    }
  }
  return new Promise((ok, no) => c.toBlob(b => (b ? ok(b) : no(new Error("That image couldn't be converted. Try another one."))), 'image/png'))
}

/** Lucide's icons: name to drawing and search words. Only loaded when someone edits an app. */
let lucide: Record<string, [string, string]> = {}
export const loadIcons = async () => {
  if (Object.keys(lucide).length) return
  const r = await fetch('/lucide.json')
  if (!r.ok) throw new Error("Couldn't load the icons. Try again.")
  lucide = await r.json()
}

/** The icon part of an app's form. Call wireIcon() once it's on the page. */
export const iconField = html`<div class="f"><span>Icon</span><div class="icbar"><button type="button" id="ch" aria-expanded="false" aria-controls="pick" aria-label="Choose icon" title="Choose icon"><span id="prev"></span><i>${ic('pencil')}</i></button><button type="button" class="btn" id="site">Use site icon</button><label class="btn file">${ic('upload')}Upload<input type="file" id="iu" accept="image/*,.svg"></label></div>
  <div id="pick" hidden><input class="in" id="iq" type="search" placeholder="Search icons" aria-label="Search icons" autocomplete="off"><div class="pickicon" id="ics"></div><small class="mut" id="more" role="status"></small><div class="pickicon" id="cols" role="group" aria-label="Color"></div></div></div>`

const words = (t: string) =>
  t
    .toLowerCase()
    .split(/[^a-z0-9]+/)
    .filter(Boolean)
/** Every word typed has to start a word in the icon's name or its search words. Names come first. */
function find(q: string) {
  const w = words(q),
    hit = (t: string, x: string) => words(t).some(y => y.startsWith(x))
  const names: string[] = [],
    tagged: string[] = []
  for (const [n, [, t]] of Object.entries(lucide))
    if (w.every(x => hit(n, x))) names.push(n)
    else if (w.every(x => hit(n + ' ' + t, x))) tagged.push(n)
  names.sort((x, y) => x.length - y.length)
  return { logos: state.icons.filter(i => w.every(x => hit(i, x))), lines: w.length ? [...names, ...tagged] : popular.filter(n => lucide[n]) }
}

const store = async (image: Blob) => (await api<{ icon: string }>('POST', '/api/images', await squareImage(image), 'image/png')).icon
/** Gets a site's own icon and keeps a copy of it. */
async function fromSite(url: string) {
  const { type, data } = await api<{ type: string; data: string }>('POST', '/api/site-icon', { url })
  return store(new Blob([Uint8Array.from(atob(data), c => c.charCodeAt(0))], { type }))
}

/**
 * Keeps `a` in step with what's chosen. Until something is, a new app gets the logo that matches its name, or its site's own icon.
 * Call the result before saving, to wait for an icon that's still on its way.
 */
export function wireIcon(el: HTMLElement, a: Badge, isNew: boolean, name: HTMLInputElement) {
  let picked = !isNew,
    site = '',
    busy: Promise<unknown> = Promise.resolve()
  const url = $<HTMLInputElement>('[name=url]', el)
  const search = $<HTMLInputElement>('#iq', el),
    file = $<HTMLInputElement>('#iu', el),
    max = 60
  const choose = (sel: string, set: (b: HTMLElement) => void) =>
    $$(sel, el).forEach(
      b =>
        (b.onclick = () => {
          set(b)
          redraw()
          maybe(`${sel}[aria-pressed=true]`, el)?.focus()
        }),
    )
  const redraw = () => {
    const own = kind(a) === 'glyph',
      { logos, lines } = find(search.value)
    if (own) a.glyph = lucide[a.icon.slice(6)]?.[0] ?? a.glyph
    put($('#prev', el), face(a))
    put(
      $('#ics', el),
      [
        ...logos.map((i): [string, Html, string] => [i, html`<img src="/icons/${i}.svg" alt="" loading="lazy">`, i]),
        ...lines.slice(0, max).map((n): [string, Html, string] => ['glyph:' + n, svg(lucide[n]?.[0]), n]),
      ].map(([v, x, t]) => html`<button type="button" data-icon="${v}" aria-pressed="${v === a.icon}" aria-label="${t}" title="${t}">${x}</button>`),
    )
    $('#more', el).textContent = !logos.length && !lines.length ? 'No icons found' : lines.length > max ? `Showing ${max} of ${lines.length}` : ''
    $('#cols', el).hidden = !own
    put(
      $('#cols', el),
      colors.map(c => html`<button type="button" data-color="${c}" aria-pressed="${c === a.color}" aria-label="Color ${c}" style="background:${c}"></button>`),
    )
    choose('[data-icon]', b => {
      a.icon = b.dataset.icon!
      picked = true
    })
    choose('[data-color]', b => (a.color = b.dataset.color!))
  }
  redraw()
  $('#ch', el).onclick = e => {
    const p = $('#pick', el)
    p.hidden = !p.hidden
    ;(e.currentTarget as HTMLElement).setAttribute('aria-expanded', String(!p.hidden))
    if (p.hidden) return
    search.value = ''
    redraw()
    search.focus()
    $('#ics', el).scrollTop = 0
  }
  search.oninput = () => {
    redraw()
    $('#ics', el).scrollTop = 0
  }
  search.onkeydown = e => {
    if (e.key === 'Enter') e.preventDefault()
  }
  file.onchange = () => {
    const f = file.files?.[0]
    file.value = ''
    if (f)
      void attempt(
        null,
        async () => {
          a.icon = await store(f)
          picked = true
          redraw()
        },
        maybe('.err', el),
      )
  }
  const take = $<HTMLButtonElement>('#site', el)
  take.onclick = () =>
    attempt(
      take,
      async () => {
        a.icon = await fromSite(url.value)
        picked = true
        redraw()
      },
      maybe('.err', el),
    )
  if (isNew)
    url.onchange = () => {
      const asked = url.value
      site = ''
      guess()
      if (picked || logo() || !url.checkValidity()) return
      busy = fromSite(asked).then(
        icon => {
          if (picked || url.value !== asked) return
          site = icon
          guess()
        },
        () => {}, // the usual icon stays
      )
    }
  const logo = () => {
    const n = name.value.toLowerCase().replace(/[^a-z0-9]/g, '')
    const plain = (i: string) => i.replace(/[^a-z0-9]/g, '')
    // "Sona" finds Sonarr, and "Plex Media Server" finds Plex. The closest one wins.
    return n.length > 2
      ? (state.icons.filter(i => plain(i).startsWith(n)).sort((x, y) => x.length - y.length)[0] ??
          state.icons.filter(i => i.length > 3 && n.startsWith(plain(i))).sort((x, y) => y.length - x.length)[0])
      : undefined
  }
  const guess = () => {
    const icon = logo() || site || 'glyph:app-window'
    if (picked || icon === a.icon) return
    a.icon = icon
    redraw()
  }
  name.oninput = guess
  return () => Promise.race([busy, new Promise(r => setTimeout(r, 4000))])
}
export const iconsOr = (fn: () => void) => loadIcons().then(fn, e => toast(said(e)))
