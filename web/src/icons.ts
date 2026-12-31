import type { Badge } from './types'
import { html, svg } from './ui'

export const kind = (a: Badge) => a.icon.split(':')[0]
const picture = (a: Badge) => (kind(a) === 'image' ? '/api/images/' + a.icon.slice(6) : `/icons/${a.icon}.svg`)
/** The drawing alone. */
export const mark = (a: Badge) => (kind(a) === 'glyph' ? svg(a.glyph) : html`<img class="${kind(a) === 'image' && 'full'}" src="${picture(a)}" alt="">`)
/** The drawing on its tile, which looks the same everywhere and in both themes. */
export const face = (a: Badge, small = false) => {
  const own = kind(a) === 'glyph'
  return html`<span class="face ${own && 'own'} ${small && 's'}" style="${own && '--c:' + a.color}">${mark(a)}</span>`
}

// A logo that this server couldn't download shows its first letter instead.
document.addEventListener(
  'error',
  e => {
    const i = e.target
    if (!(i instanceof HTMLImageElement) || !i.getAttribute('src')?.startsWith('/icons/')) return
    const letter = i.getAttribute('src')!.slice(7, 8).toUpperCase()
    i.src = `data:image/svg+xml,<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><text x="12" y="19" text-anchor="middle" font-family="system-ui,sans-serif" font-size="20" font-weight="600" fill="%2339424f">${letter}</text></svg>`
  },
  true,
)
