import { confirmed } from './again'
import { api, attempt } from './api'
import { dialog, foot } from './dialog'
import { codeField, onSubmit } from './gate'
import { itile, named } from './parts'
import { draw } from './router'
import type { Account } from './types'
import { $, $$, err, html, input, maybe, raw, toast, twice } from './ui'

// Someone's own email address and phone number.

export type Channel = 'email' | 'phone'
const words = {
  email: { name: 'Email', icon: 'mail', type: 'email', hint: '', code: 'Two-factor codes by email', note: '' },
  phone: {
    name: 'Phone',
    icon: 'phone',
    type: 'tel',
    hint: 'With country code, like +1 555 010 1234',
    code: 'Two-factor codes by text',
    note: 'Less secure than an authenticator app',
  },
} as const

export const contactRows = (a: Account) =>
  (['email', 'phone'] as const).map(c => {
    const { address, verified } = a[c],
      w = words[c]
    return html`<div class="row">${named(itile(w.icon), w.name, address || 'Not set')}${address && html`<span class="pill ${verified && 'ok'}">${verified ? 'Verified' : 'Not verified'}</span>`}${address && !verified && a[c].canSend && html`<button class="btn" data-verify="${c}">Verify</button>`}<button class="btn" data-contact="${c}">${address ? 'Change' : 'Add'}</button></div>`
  })

/** The address changes only once the code sent to the new one comes back. */
export function wireContact(view: HTMLElement, a: Account) {
  $$<HTMLButtonElement>('[data-contact]', view).forEach(
    b =>
      (b.onclick = () =>
        attempt(b, async () => {
          await confirmed()
          change(b.dataset.contact as Channel, a)
        })),
  )
  $$<HTMLButtonElement>('[data-verify]', view).forEach(
    b =>
      (b.onclick = () => {
        const c = b.dataset.verify as Channel
        return attempt(b, () => send(c, a[c].address))
      }),
  )
}

async function send(c: Channel, address: string) {
  const r = await api<{ code?: boolean }>('PUT', '/api/account/contact/' + c, { address })
  if (r.code) return verify(c, address)
  await draw()
  toast('Saved')
}

function change(c: Channel, a: Account) {
  const { address, canSend } = a[c],
    w = words[c]
  const d = dialog(
    address ? `Change ${w.name.toLowerCase()}` : `Add ${w.name.toLowerCase()}`,
    html`<form novalidate>${err}<label class="f">${w.name}<input class="in" name="address" type="${w.type}" value="${address}" autocomplete="${c === 'email' ? 'email' : 'tel'}" maxlength="254" required>${w.hint && html`<small class="mut">${w.hint}</small>`}</label>
    ${foot(html`${address && html`<button type="button" class="btn danger left" id="rm">Remove</button>`}<button class="btn pri">${canSend ? 'Send code' : 'Save'}</button>`)}</form>`,
  )
  input(d, 'address').focus()
  onSubmit($<HTMLFormElement>('form', d), f => send(c, input(f, 'address').value.trim()))
  twice(maybe('#rm', d), 'Confirm remove', b =>
    attempt(
      b,
      async () => {
        await api('DELETE', '/api/account/contact/' + c)
        await draw()
        toast(`${w.name} removed`)
      },
      $('.err', d),
    ),
  )
}

function verify(c: Channel, address: string) {
  const w = words[c]
  const d = dialog(
    `Verify ${w.name.toLowerCase()}`,
    html`<form><p class="lead">Enter the code we sent to ${address}.</p>${err}${codeField}${foot(html`<button type="button" class="btn left" id="again">Send a new code</button><button class="btn pri">Verify</button>`)}</form>`,
  )
  input(d, 'code').focus()
  const again = $<HTMLButtonElement>('#again', d)
  again.onclick = () =>
    attempt(
      again,
      async () => {
        await send(c, address)
        toast('Code sent')
      },
      $('.err', d),
    )
  onSubmit($<HTMLFormElement>('form', d), async f => {
    await api('POST', `/api/account/contact/${c}/verify`, { code: input(f, 'code').value })
    await draw()
    toast(`${w.name} verified`)
  })
}

/** Sign-in codes by email and text, when an admin allows them. */
export const codeRows = (a: Account) =>
  a.password && a.messageCodes
    ? (['email', 'phone'] as const)
        .filter(c => a[c].canSend)
        .map(c => {
          const w = words[c],
            text = a[c].verified
              ? [a[c].address, w.note].filter(Boolean).join('. ')
              : `Verify your ${c === 'email' ? 'email' : 'phone number'} in Profile first`
          return html`<label class="row">${named(itile(c === 'email' ? 'mail' : 'phone'), w.code, text)}<input type="checkbox" role="switch" class="switch" name="codes-${c}" ${a[c].codes && raw('checked')} ${!a[c].verified && raw('disabled')}></label>`
        })
    : []

export function wireCodes(view: HTMLElement) {
  $$<HTMLInputElement>('[name^=codes-]', view).forEach(i => {
    i.id = i.name // focus comes back to it after a redraw
    i.onchange = () => {
      const on = i.checked
      void attempt(i, async () => {
        try {
          await api('PUT', `/api/account/contact/${i.name.slice(6)}/codes`, { on })
        } catch (e) {
          i.checked = !on
          throw e
        }
        await draw()
        toast('Saved')
      })
    }
  })
}
