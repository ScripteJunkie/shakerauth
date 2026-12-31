// Safari on iPhones and iPads shows a page under the clock and its toolbar only if nothing on it is fixed to the edge of the screen,
// and only what's above the start of the page once it has scrolled. So there the page is taller than the screen, held a little way
// down, and what scrolls is inside it. theme.ts decides, and the sizes are in launcher.css.

const pinned = document.documentElement.classList.contains('pin'),
  down = 100 // --pin

/** What scrolls when the launcher or a sign-in page does. */
export const scroller = () => (pinned ? document.getElementById('root')! : document.documentElement)

/** Whether a scroll was only the page being put back. */
export const held = (e: Event) => pinned && e.target === document

if (pinned) {
  history.scrollRestoration = 'manual'
  const hold = () => {
    if (Math.abs(scrollY - down) > 0.5) scrollTo(0, down)
  }
  hold()
  addEventListener('scroll', hold, { passive: true })
  addEventListener('resize', hold)
  addEventListener('pageshow', hold)

  // The browser would move the page to show a field above the keyboard. Since it's held, what the field is in moves instead.
  const seen = window.visualViewport,
    root = document.documentElement
  let raised: HTMLElement | undefined
  const reveal = () => {
    hold()
    const keys = seen ? Math.max(0, innerHeight - seen.height) : 0,
      open = keys > 120,
      el = document.activeElement
    root.style.setProperty('--keys', open ? `${keys}px` : '0px')
    if (raised) raised.style.translate = ''
    raised = undefined
    if (!open || !(el instanceof HTMLElement) || !el.matches('input, textarea, select')) return
    const over = () => el.getBoundingClientRect().bottom - (seen!.height - 72) // and the bar above the keys
    for (let up = el.parentElement; up && over() > 0; up = up.parentElement) if (/auto|scroll/.test(getComputedStyle(up).overflowY)) up.scrollTop += over()
    const dialog = el.closest('dialog')
    if (dialog && over() > 0) {
      raised = dialog
      dialog.style.translate = `0 ${-over()}px`
    }
  }
  seen?.addEventListener('resize', reveal)
  addEventListener('focusin', () => requestAnimationFrame(reveal))
}
