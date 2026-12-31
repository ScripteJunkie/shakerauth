export {}
// Runs before the page is drawn, so it never flashes the wrong theme.
{
  let theme = ''
  try {
    theme = localStorage.theme ?? ''
    // Older versions kept more than this, including usernames, and let the browser keep an uploaded wallpaper.
    // Asking for it again takes it out.
    if (localStorage.look) void fetch('/api/wallpaper?v=' + JSON.parse(localStorage.look).rev, { cache: 'reload' })
    for (const key of Object.keys(localStorage)) if (key !== 'theme') localStorage.removeItem(key)
  } catch {
    // storage is optional
  }
  // Safari on iPhones and iPads: see pin.ts.
  if (CSS.supports('-webkit-touch-callout', 'none')) document.documentElement.classList.add('pin')
  document.documentElement.dataset.theme = theme || (matchMedia('(prefers-color-scheme:dark)').matches ? 'dark' : 'light')
}
