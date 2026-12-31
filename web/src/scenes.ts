import { scenes } from './shaders'
import { $, maybe } from './ui'

// Runs an animated wallpaper: one canvas over the wallpaper's still image, which shows whenever this can't run.
// To save power it draws few pixels, 15 to 30 times a second, and not in a hidden tab.

/** When each still image was taken, so the animation starts from it. */
const START = 20
const calm = matchMedia('(prefers-reduced-motion: reduce)')

interface Running {
  id: string
  canvas: HTMLCanvasElement
  gl: WebGLRenderingContext
  size: WebGLUniformLocation | null
  time: WebGLUniformLocation | null
  /** Lowered when this device can't keep up. */
  scale: number
}
let now: Running | null = null,
  wanted = '',
  given = '', // what this device turned out to be too slow for
  frame = 0,
  t = START,
  last = 0,
  late = 0

function start(id: string): Running | null {
  const canvas = document.createElement('canvas'),
    // Without a graphics card this would keep the processor busy instead.
    gl = canvas.getContext('webgl', { alpha: false, antialias: false, depth: false, powerPreference: 'low-power', failIfMajorPerformanceCaveat: true })
  if (!gl) return null
  const program = gl.createProgram()
  for (const [kind, code] of [
    [gl.VERTEX_SHADER, 'attribute vec2 a;void main(){gl_Position=vec4(a,0,1);}'],
    [gl.FRAGMENT_SHADER, scenes[id]!.code],
  ] as const) {
    const shader = gl.createShader(kind)
    if (!shader) return null
    gl.shaderSource(shader, code)
    gl.compileShader(shader)
    gl.attachShader(program, shader)
  }
  gl.bindAttribLocation(program, 0, 'a')
  gl.linkProgram(program)
  if (!gl.getProgramParameter(program, gl.LINK_STATUS)) return null
  gl.useProgram(program)
  gl.bindBuffer(gl.ARRAY_BUFFER, gl.createBuffer())
  gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 3, -1, -1, 3]), gl.STATIC_DRAW) // one triangle covers it all
  gl.enableVertexAttribArray(0)
  gl.vertexAttribPointer(0, 2, gl.FLOAT, false, 0, 0)
  canvas.className = 'scene'
  canvas.ariaHidden = 'true'
  canvas.addEventListener('webglcontextlost', () => now?.canvas === canvas && end())
  return { id, canvas, gl, size: gl.getUniformLocation(program, 'r'), time: gl.getUniformLocation(program, 't'), scale: 1 }
}
function end() {
  cancelAnimationFrame(frame)
  frame = 0
  if (!now) return
  now.canvas.remove()
  maybe('.preview .scene')?.remove()
  now.gl.getExtension('WEBGL_lose_context')?.loseContext()
  now = null
}

/** Copies the picture that was just drawn into the preview in Appearance, if it's open. */
function mirror(from: HTMLCanvasElement) {
  const preview = maybe('.preview')
  if (!preview) return
  let to = maybe<HTMLCanvasElement>('.scene', preview)
  if (!to) {
    to = document.createElement('canvas')
    to.className = 'scene'
    preview.append(to)
  }
  const k = Math.min(2, devicePixelRatio),
    [w, h] = [Math.round(preview.clientWidth * k), Math.round(preview.clientHeight * k)]
  if (to.width !== w || to.height !== h) {
    to.width = w
    to.height = h
  }
  // The middle of it, as large as fits, the same as the still.
  const s = Math.min(from.width / w, from.height / h)
  to.getContext('2d')?.drawImage(from, (from.width - w * s) / 2, (from.height - h * s) / 2, w * s, h * s, 0, 0, w, h)
}
function draw(at: number) {
  frame = 0
  if (!now) return
  const on = $('#wall .pic')
  frame = requestAnimationFrame(draw)
  const moved = now.canvas.parentElement !== on
  if (moved) on.append(now.canvas)
  const { rate, pixels } = scenes[now.id]!,
    gap = at - last
  if (!moved && gap < 1000 / rate - 4) return
  // Too slow for a while: draw fewer pixels, and in the end show the still image.
  late = gap > 1800 / rate && gap < 1000 ? late + 1 : Math.max(0, late - 0.25)
  if (late > 40) {
    late = 0
    now.scale *= 0.6
    if (now.scale < 0.3) {
      given = now.id
      return end()
    }
  }
  t += Math.min(gap, 100) / 1000
  last = at
  const { canvas, gl, size, time, scale } = now
  const box = on.getBoundingClientRect(),
    k = Math.min(1, devicePixelRatio, Math.sqrt((pixels * scale) / Math.max(1, box.width * box.height))),
    [w, h] = [Math.max(1, Math.round(box.width * k)), Math.max(1, Math.round(box.height * k))]
  if (canvas.width !== w || canvas.height !== h) {
    canvas.width = w
    canvas.height = h
    gl.viewport(0, 0, w, h)
    gl.uniform2f(size, w, h)
  }
  gl.uniform1f(time, t)
  gl.drawArrays(gl.TRIANGLES, 0, 3)
  mirror(canvas)
}

/** Shows this wallpaper's animation if it has one. */
export function play(id = wanted) {
  wanted = id
  if (!scenes[id] || calm.matches || id === given) return end()
  if (now?.id !== id) {
    end()
    t = START
    late = 0
    now = start(id)
    now?.canvas.animate([{ opacity: 0 }, { opacity: 1 }], 900)
  }
  if (now && !frame) {
    last = performance.now() - 1000 // draw right away
    frame = requestAnimationFrame(draw)
  }
}
calm.addEventListener('change', () => play())
