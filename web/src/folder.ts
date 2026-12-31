import { $, $$, maybe } from './ui'

const spring = 'linear(0, 0.009, 0.035 2.1%, 0.141 4.4%, 0.723 12.9%, 0.938 16.7%, 1.017 20.5%, 1.049 24.5%, 1.045 30%, 1.012 42%, 0.999 55%, 1)'
const calm = () => matchMedia('(prefers-reduced-motion: reduce)').matches
let tile: HTMLElement | null = null

/** The folder's tile is gone from the launcher while it's open: it became the panel. */
export function liftTile(t: Element | undefined) {
  tile = t instanceof HTMLElement ? t : null
  maybe('.fold', tile ?? undefined)?.classList.toggle('lifted', !!tile)
}

/** Grows the panel out of the folder's tile, or back into it, with each app going to or from its place in the tile. */
function move(d: HTMLElement, opening: boolean) {
  const fold = tile?.isConnected && maybe('.fold', tile)
  if (!fold || calm()) return
  const from = fold.getBoundingClientRect(),
    to = d.getBoundingClientRect(),
    minis = $$('.face', fold).map(f => f.getBoundingClientRect()),
    time: KeyframeAnimationOptions = opening
      ? { duration: 480, easing: spring, fill: 'backwards' }
      : { duration: 230, easing: 'cubic-bezier(.4,0,.2,1)', fill: 'forwards', direction: 'reverse' },
    all: Animation[] = []
  all.push(
    $('.fbg', d).animate(
      [
        {
          inset: `${from.top - to.top}px ${to.right - from.right}px ${to.bottom - from.bottom}px ${from.left - to.left}px`,
          borderRadius: getComputedStyle(fold).borderRadius,
        },
        { inset: '0px', borderRadius: '30px' },
      ],
      time,
    ),
  )
  $$('.tile', d).forEach((t, i) => {
    const f = $('.face', t),
      r = f.getBoundingClientRect(),
      m = minis[i] ?? minis.at(-1)!
    all.push(
      f.animate(
        [
          { transform: `translate(${m.left - r.left}px, ${m.top - r.top}px) scale(${m.width / r.width})`, opacity: i < minis.length ? 1 : 0 },
          { transform: 'none', opacity: 1 },
        ],
        {
          ...time,
          ...(opening && { delay: Math.min(i, 8) * 8 }),
        },
      ),
    )
  })
  for (const x of [$('.fh', d), ...$$('.lbl', d)])
    all.push(
      x.animate(
        [{ opacity: 0 }, { opacity: 1 }],
        opening ? { duration: 160, delay: 50, fill: 'backwards' } : { duration: 90, fill: 'forwards', direction: 'reverse' },
      ),
    )
  d.classList.add('moving')
  return Promise.allSettled(all.map(a => a.finished)).then(() => {
    d.classList.remove('moving')
    if (!opening) all.forEach(a => a.cancel())
  })
}
export const grow = () => void move($('#folder'), true)

let closing = false
export async function shutFolder() {
  const d = $<HTMLDialogElement>('#folder')
  if (closing || !d.open) return
  closing = true
  d.classList.add('closing')
  await move(d, false)
  d.close()
  closing = false
}
$('#folder').addEventListener('cancel', e => {
  e.preventDefault()
  void shutFolder()
})
$('#folder').addEventListener('close', () => {
  $('#folder').classList.remove('closing')
  maybe('.lifted')?.classList.remove('lifted')
  tile = null
})

/** A folder's tile takes in what was dropped on it. */
export const pop = (t: Element | undefined | null) =>
  !calm() && t && maybe('.face', t)?.animate([{ scale: 0.86 }, { scale: 1 }], { duration: 520, easing: spring })
