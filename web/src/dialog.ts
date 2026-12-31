import { $, $$, Html, html, ic, put, raw, toast } from './ui'

/** The one kind of window: a title, then a body that scrolls. End it with foot() to keep the buttons in view. */
export const dialog = (title: string, body: Html) => {
  const d = $<HTMLDialogElement>('#dialog')
  put(
    d,
    html`<div class="dh"><h2 id="dt" tabindex="-1" autofocus>${title}</h2><button class="iconbtn" aria-label="Close" data-close>${ic('x')}</button></div><div class="db">${body}</div>`,
  )
  d.setAttribute('aria-labelledby', 'dt')
  $('[data-close]', d).onclick = () => d.close()
  if (!d.open) d.showModal()
  return d
}
export const foot = (buttons: Html) => html`<div class="foot">${buttons}</div>`

// A click on the backdrop closes it.
for (const id of ['#dialog', '#palette', '#folder'])
  $<HTMLDialogElement>(id).addEventListener('click', e => {
    const d = e.currentTarget as HTMLDialogElement
    // The same as Escape, so a dialog can close its own way.
    if (e.target === d && d.dispatchEvent(new Event('cancel', { cancelable: true }))) d.close()
  })

/** One setting: what it is on the left, its control on the right. */
export const row = (title: Html | string, text: Html | string | false, control?: Html | false) =>
  html`<div class="row"><span><b>${title}</b>${text && html`<small>${text}</small>`}</span>${control}</div>`
export const toggle = (name: string, on: boolean, title: string, text = '', off = false) =>
  html`<label class="row"><span><b>${title}</b>${text && html`<small>${text}</small>`}</span><input type="checkbox" role="switch" class="switch" name="${name}" ${on && raw('checked')} ${off && raw('disabled')}></label>`

export const copyable = (label: string, text: string) =>
  html`<div class="f"><span>${label}</span><div class="copy"><code>${text}</code><button type="button" class="link" data-copy="${text}">Copy</button></div></div>`
export const wireCopy = (d: HTMLElement) =>
  $$('[data-copy]', d).forEach(
    b =>
      (b.onclick = async () => {
        try {
          await navigator.clipboard.writeText(b.dataset.copy ?? '')
          toast('Copied')
        } catch {
          toast("Couldn't copy. Select the text instead.")
        }
      }),
  )
