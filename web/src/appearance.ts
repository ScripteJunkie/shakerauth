import { api, attempt } from './api'
import { row, toggle } from './dialog'
import { editClock, homeClock } from './homeclock'
import { launcher, showClock, slotTile } from './launcher'
import { slots } from './layout'
import { look, phone, saveLook, view as shownAs, wallImage, walls } from './look'
import { part } from './parts'
import type { Look } from './types'
import { $, $$, Html, html, ic, maybe, put, raw, refocus } from './ui'

type Dial = 'dim' | 'blur' | 'size'
const seg = (name: string, key: 'theme' | 'view', list: [string, string][]) =>
  row(
    name,
    false,
    html`<div class="seg" role="group" aria-label="${name}">${list.map(([v, t]) => html`<button id="${key}-${v || 'auto'}" data-set="${key}" value="${v}" aria-pressed="${look[key] === v}">${t}</button>`)}</div>`,
  )
const dial = (name: string, key: Dial, min: number, max: number, step: number) =>
  html`<label class="row"><span><b>${name}</b></span><input type="range" data-dial="${key}" min="${min}" max="${max}" step="${step}" value="${look[key]}"></label>`
const kinds = [
  ['art', 'Art'],
  ['space', 'Space'],
  ['animated', 'Animated'],
  ['gradient', 'Gradients'],
  ['shape', 'Shapes'],
  ['own', 'Your image'],
] as const
type Kind = (typeof kinds)[number][0]
/** The category on show. It starts on the one that's in use. */
let kind: Kind = 'art'

const picture = (id: string, name: string, image: string) =>
  html`<button id="wall-${id}" data-wall="${id}" aria-pressed="${look.wallpaper === id}" style="background-image:${image}"><span>${name}</span></button>`
const gallery = () =>
  html`<label class="row"><span><b>Category</b></span><select class="in" id="kind">${kinds.map(([k, t]) => html`<option value="${k}" ${k === kind && raw('selected')}>${t}</option>`)}</select></label>${pictures()}`
const pictures = () =>
  html`<div class="walls" role="group" aria-label="Wallpapers">${walls.filter(w => w.kind === kind).map(w => picture(w.id, w.name, wallImage(w.id, '-thumb')))}${
    kind === 'own' &&
    html`${look.rev > 0 && picture('own', 'Your image', `url(/api/wallpaper?rev=${look.rev})`)}
    <label class="file">${ic('upload')}<b>${look.rev > 0 ? 'Replace' : 'Upload'}</b><input type="file" accept="image/*" id="up"></label>`
  }</div>`

/** The launcher in small, with the person's own apps. */
const preview = (): Html => {
  const cards = shownAs() === 'cards'
  return html`<div class="preview" aria-hidden="true" inert>${homeClock(true)}<div class="launch ${!cards && 'icons'}">${slots()
    .filter(s => !s.widget)
    .slice(0, cards ? 4 : 5)
    .map(s => slotTile(s, cards))}</div></div>`
}

export async function appearance(view: HTMLElement) {
  if (!view.isConnected) kind = walls.find(w => w.id === look.wallpaper)?.kind ?? 'own' // just opened
  put(
    view,
    html`<header class="head"><h1>Appearance</h1></header>${preview()}<div class="stack">
    ${part(
      'Theme',
      seg('Mode', 'theme', [
        ['', 'Auto'],
        ['light', 'Light'],
        ['dark', 'Dark'],
      ]),
    )}
    ${part(
      'Wallpaper',
      html`${gallery()}
      ${dial('Dim', 'dim', 0, 0.7, 0.01)}${dial('Blur', 'blur', 0, 30, 1)}`,
    )}
    ${part(
      'Home screen',
      html`${
        !phone.matches &&
        seg('Show apps as', 'view', [
          ['cards', 'Cards'],
          ['icons', 'Icons'],
        ])
      }${shownAs() === 'icons' ? html`${dial('Icon size', 'size', 60, 112, 4)}${toggle('names', !look.hideNames, 'Show app names')}` : raw('')}${row('Clock and date', false, html`<button class="btn" id="clock">Edit</button>`)}`,
    )}</div>`,
  )
  const redo = async () => {
    const id = document.activeElement?.id,
      top = view.scrollTop
    await appearance(view)
    view.scrollTop = top
    if (id) refocus(maybe('#' + CSS.escape(id), view))
  }
  $$<HTMLButtonElement>('[data-set]', view).forEach(
    b =>
      (b.onclick = () => {
        if (b.dataset.set === 'theme') look.theme = b.value as Look['theme']
        else look.view = b.value as Look['view']
        saveLook()
        void redo()
      }),
  )
  const names = maybe<HTMLInputElement>('[name=names]', view)
  if (names)
    names.onchange = () => {
      look.hideNames = !names.checked
      saveLook()
      if (maybe('#home')) launcher()
    }
  const category = $<HTMLSelectElement>('#kind', view)
  category.onchange = () => {
    kind = category.value as Kind
    // Only the pictures, or a phone opens the list again for the new one.
    $('.walls', view).outerHTML = String(pictures())
    wirePictures()
  }
  $('#clock', view).onclick = () =>
    editClock(() => {
      showClock()
      const small = maybe('.preview .when', view)
      if (small || !look.hideClock) {
        small?.remove()
        $('.preview', view).insertAdjacentHTML('afterbegin', String(homeClock(true)))
      }
    })
  $$<HTMLInputElement>('[data-dial]', view).forEach(
    i =>
      (i.oninput = () => {
        look[i.dataset.dial as Dial] = +i.value
        saveLook()
      }),
  )
  const wirePictures = () => {
    $$('[data-wall]', view).forEach(
      b =>
        (b.onclick = () => {
          look.wallpaper = b.dataset.wall!
          look.dim = walls.find(w => w.id === look.wallpaper)?.dim ?? look.dim
          saveLook()
          void redo()
        }),
    )
    const up = maybe<HTMLInputElement>('#up', view)
    if (up)
      up.onchange = () => {
        const f = up.files?.[0]
        if (f)
          void attempt(up, async () => {
            await upload(f)
            await redo()
          })
      }
  }
  wirePictures()
}

// Shrink the photo, then darken it just enough for white text to stay readable.
async function upload(file: File) {
  let img: ImageBitmap
  try {
    img = await createImageBitmap(file)
  } catch {
    throw new Error("That file isn't an image this browser can open.")
  }
  const scale = Math.min(1, 2560 / Math.max(img.width, img.height)),
    c = document.createElement('canvas')
  c.width = Math.round(img.width * scale)
  c.height = Math.round(img.height * scale)
  pen(c).drawImage(img, 0, 0, c.width, c.height)
  await api('POST', '/api/wallpaper', await new Promise(r => c.toBlob(r, 'image/jpeg', 0.86)), 'image/jpeg')
  const t = document.createElement('canvas')
  t.width = t.height = 24
  const x = pen(t)
  x.drawImage(img, 0, 0, 24, 24)
  const p = x.getImageData(0, 0, 24, 24).data
  let sum = 0
  for (let i = 0; i < p.length; i += 4) sum += (0.21 * p[i]! + 0.72 * p[i + 1]! + 0.07 * p[i + 2]!) / 255
  look.wallpaper = 'own'
  look.rev = Date.now()
  look.dim = Math.min(0.55, Math.max(0.08, +((sum / 576) * 0.7).toFixed(2)))
  saveLook()
}

export function pen(c: HTMLCanvasElement) {
  const x = c.getContext('2d', { willReadFrequently: true })
  if (!x) throw new Error("This browser can't work with images.")
  return x
}
