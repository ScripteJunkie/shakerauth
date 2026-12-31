import { $$, html } from './ui'

// The moon as it looks from Earth. Each pixel is lit by the sun from where it is that day, using which way the ground there
// faces, so the craters along the edge of the night have shadows.

const wide = 560
interface Ground {
  color: Uint8ClampedArray
  slope: Uint8ClampedArray
}
let ground: Ground | null = null,
  asked = false
async function look() {
  asked = true
  const read = async (src: string) => {
    const i = new Image()
    i.src = src
    await i.decode()
    const c = document.createElement('canvas')
    c.width = c.height = wide
    const x = c.getContext('2d', { willReadFrequently: true })!
    x.drawImage(i, 0, 0, wide, wide)
    return x.getImageData(0, 0, wide, wide).data
  }
  const [color, slope] = await Promise.all([read('/moon.jpg'), read('/moon-slopes.webp')])
  ground = { color, slope }
  $$('[data-moon]').forEach(el => {
    const [p, size] = el.dataset.moon!.split(' ').map(Number)
    el.style.backgroundImage = `url(${draw(p!, size!)})`
  })
}

const drawn = new Map<string, string>()
function draw(p: number, size: number) {
  const key = p + ' ' + size
  let url = drawn.get(key)
  if (url) return url
  const { color, slope } = ground!,
    c = document.createElement('canvas')
  c.width = c.height = size
  const x = c.getContext('2d')!,
    out = x.createImageData(size, size),
    a = p * 2 * Math.PI,
    [sx, sz] = [Math.sin(a), -Math.cos(a)],
    step = wide / size
  for (let py = 0; py < size; py++)
    for (let px = 0; px < size; px++) {
      const X = ((px + 0.5) / size) * 2 - 1,
        Y = ((py + 0.5) / size) * 2 - 1,
        r = Math.hypot(X, Y),
        o = (py * size + px) * 4
      if (r >= 1 + 1 / size) continue
      const z = Math.sqrt(Math.max(0, 1 - r * r)),
        // Averaged over what ends up in this pixel.
        n = Math.max(1, Math.round(step)),
        [x0, y0] = [Math.floor(px * step), Math.floor(py * step)]
      let [R, G, B, u, w] = [0, 0, 0, 0, 0]
      for (let j = 0; j < n; j++)
        for (let i = 0; i < n; i++) {
          const k = (Math.min(wide - 1, y0 + j) * wide + Math.min(wide - 1, x0 + i)) * 4
          R += color[k]!
          G += color[k + 1]!
          B += color[k + 2]!
          u += slope[k]!
          w += slope[k + 2]!
        }
      const all = n * n,
        // How high the sun is there, over flat ground and over the slope.
        flat = X * sx + z * sz,
        high = ((u / all / 255) * 2 - 1) * sx + ((w / all / 255) * 2 - 1) * sz,
        // The moon is nearly as bright at its edge as in its middle.
        day = high > 0 ? Math.min(1.2, (2.7 * high) / (high + Math.max(0.12, z))) : 0,
        light = day * Math.min(1, Math.max(0, (flat + 0.06) / 0.12)),
        // The dark side is lit a little by the Earth, more when the Earth is full there. Small ones need more to be seen at all.
        dim = (size < 100 ? 0.11 : 0.045) + 0.045 * Math.max(0, -sz)
      out.data[o] = (R / all) * (light + dim * 0.8)
      out.data[o + 1] = (G / all) * (light + dim * 0.92)
      out.data[o + 2] = (B / all) * (light + dim * 1.25)
      out.data[o + 3] = 255 * Math.min(1, Math.max(0, (1 - r) * (size / 2) + 0.5))
    }
  x.putImageData(out, 0, 0)
  url = c.toDataURL()
  if (drawn.size > 300) drawn.clear()
  drawn.set(key, url)
  return url
}

/** `p` is how far through its month it is. South of the equator it's the other way up. `size` is how many pixels to draw. */
export const moonAt = (p: number, south: boolean, size = 480) => {
  const at = Math.round(p * 240) / 240
  if (!ground && !asked) void look().catch(() => (asked = false))
  return html`<span class="luna ${south && 'south'}" data-moon="${at} ${size}" style="${ground && `background-image:url(${draw(at, size)})`}" aria-hidden="true"></span>`
}
