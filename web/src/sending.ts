import { confirmed } from './again'
import { api, attempt } from './api'
import { dialog, foot, row, toggle } from './dialog'
import { onSubmit } from './gate'
import { part } from './parts'
import { draw } from './router'
import type { Account, Mail, Settings, Texts } from './types'
import { $, err, html, input, maybe, raw, toast, twice } from './ui'

// Settings for sending email and text messages.

const setUp = (id: string, there: boolean) =>
  html`<span class="btns">${there && html`<button class="btn" id="${id}-test">Send test</button>`}<button class="btn" id="${id}">${there ? 'Change' : 'Set up'}</button></span>`

export const sendingParts = (s: Settings) =>
  part(
    'Messages',
    html`${row('Email', s.mail ? `${s.mail.from} through ${s.mail.host}` : 'Not set up', setUp('mail', !!s.mail))}
    ${row('Text messages', s.texts ? (s.texts.kind === 'twilio' ? `Twilio, from ${s.texts.from}` : new URL(s.texts.url).host) : 'Not set up', setUp('texts', !!s.texts))}`,
    'Sends invites, password resets and codes.',
  )

export function wireSending(view: HTMLElement, s: Settings) {
  const open = (id: string, form: () => void) => {
    const b = $<HTMLButtonElement>(id, view)
    b.onclick = () =>
      attempt(b, async () => {
        await confirmed()
        form()
      })
  }
  open('#mail', () => mailForm(s.mail))
  open('#texts', () => textForm(s.texts))
  for (const c of ['mail', 'texts'] as const) {
    const b = maybe<HTMLButtonElement>(`#${c}-test`, view)
    if (b) b.onclick = () => attempt(b, () => test(c))
  }
}

async function test(what: 'mail' | 'texts') {
  await confirmed()
  const mail = what === 'mail',
    a = await api<Account>('GET', '/api/account')
  const d = dialog(
    mail ? 'Send test email' : 'Send test text',
    html`<form novalidate>${err}<label class="f">To<input class="in" name="to" type="${mail ? 'email' : 'tel'}" value="${mail ? a.email.address : a.phone.address}" autocomplete="off" required></label>${foot(html`<button class="btn pri">Send</button>`)}</form>`,
  )
  input(d, 'to').focus()
  onSubmit($<HTMLFormElement>('form', d), async f => {
    await api('POST', `/api/settings/${what}/test`, { to: input(f, 'to').value })
    d.close()
    toast('Test sent')
  })
}

const saved = async (done: string) => {
  await draw()
  toast(done)
}
const remove = (d: HTMLElement, what: 'mail' | 'texts') =>
  twice(maybe('#rm', d), 'Confirm remove', b =>
    attempt(
      b,
      async () => {
        await api('DELETE', '/api/settings/' + what)
        await saved('Removed')
      },
      $('.err', d),
    ),
  )
const buttons = (there: boolean) =>
  foot(html`${there && html`<button type="button" class="btn danger left" id="rm">Remove</button>`}<button class="btn pri">Save</button>`)
const secret = (label: string, there: boolean) =>
  html`<label class="f">${label}<input class="in" name="secret" type="password" autocomplete="new-password" maxlength="1000" placeholder="${there ? 'Not changed' : ''}"></label>`
const option = (v: string, text: string, now: string) => html`<option value="${v}" ${v === now && raw('selected')}>${text}</option>`

function mailForm(m: Mail | null) {
  const d = dialog(
    'Email',
    html`<form novalidate>${err}<div class="pair"><label class="f">Server<input class="in" name="host" value="${m?.host}" placeholder="smtp.example.com" autocapitalize="none" spellcheck="false" autocomplete="off" required></label>
    <label class="f">Port<input class="in" name="port" value="${m?.port ?? 587}" inputmode="numeric" autocomplete="off" required></label></div>
    <label class="f">Encryption<select class="in" name="security">${[
      ['', 'Automatic'],
      ['starttls', 'STARTTLS'],
      ['tls', 'TLS'],
      ['none', 'None'],
    ].map(([v, t]) =>
      option(v!, t!, m?.security ?? ''),
    )}</select><small class="mut" id="plain" hidden>Your password and messages can be read on the network.</small></label>
    <div class="pair"><label class="f">Username<input class="in" name="username" value="${m?.username}" autocapitalize="none" spellcheck="false" autocomplete="off"></label>${secret('Password', !!m?.username)}</div>
    <label class="f">From address<input class="in" name="from" type="email" value="${m?.from}" placeholder="auth@example.com" autocomplete="off" required></label>
    <div class="rows">${toggle('insecure', !!m?.insecure, 'Allow self-signed certificates', 'Only for a mail server on your own network')}</div>${buttons(!!m)}</form>`,
  )
  const form = $<HTMLFormElement>('form', d),
    how = $<HTMLSelectElement>('[name=security]', d),
    say = () => ($('#plain', d).hidden = how.value !== 'none')
  how.onchange = say
  say()
  remove(d, 'mail')
  onSubmit(form, async f => {
    await api('PUT', '/api/settings/mail', {
      host: input(f, 'host').value,
      port: Number(input(f, 'port').value) || 0,
      security: how.value,
      username: input(f, 'username').value,
      password: input(f, 'secret').value,
      from: input(f, 'from').value,
      insecure: input(f, 'insecure').checked,
    })
    await saved('Saved')
  })
}

function textForm(t: Texts | null) {
  const d = dialog(
    'Text messages',
    html`<form novalidate>${err}<label class="f">Service<select class="in" name="kind">${option('twilio', 'Twilio', t?.kind ?? 'twilio')}${option('webhook', 'Webhook', t?.kind ?? 'twilio')}</select></label>
    <div data-kind="twilio"><label class="f">Account SID<input class="in" name="sid" value="${t?.sid}" autocapitalize="none" spellcheck="false" autocomplete="off"></label>
    <label class="f">From<input class="in" name="from" value="${t?.from}" placeholder="+1 555 010 1234" autocomplete="off"><small class="mut">A phone number, sender name or messaging service SID</small></label></div>
    <div data-kind="webhook"><label class="f">URL<input class="in" name="url" type="url" value="${t?.url}" placeholder="https://" autocomplete="off"><small class="mut">Gets a POST request with "to" and "message" as JSON</small></label>
    <label class="f">Header name (optional)<input class="in" name="header" value="${t?.header}" placeholder="Authorization" autocapitalize="none" spellcheck="false" autocomplete="off"></label></div>
    <div id="secret">${secret('Auth token', !!t)}</div>${buttons(!!t)}</form>`,
  )
  const form = $<HTMLFormElement>('form', d),
    kind = $<HTMLSelectElement>('[name=kind]', d),
    header = input(d, 'header')
  const say = () => {
    for (const k of ['twilio', 'webhook']) $(`[data-kind=${k}]`, d).hidden = k !== kind.value
    const twilio = kind.value === 'twilio'
    $('#secret', d).hidden = !twilio && !header.value.trim()
    $('#secret .f', d).firstChild!.textContent = twilio ? 'Auth token' : 'Header value'
  }
  kind.onchange = say
  header.oninput = say
  say()
  remove(d, 'texts')
  onSubmit(form, async f => {
    const v = (n: string) => input(f, n).value
    await api('PUT', '/api/settings/texts', { kind: kind.value, sid: v('sid'), from: v('from'), url: v('url'), header: v('header'), secret: v('secret') })
    await saved('Saved')
  })
}
