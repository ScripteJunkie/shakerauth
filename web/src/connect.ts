import { api, attempt, Failure } from './api'
import { brief } from './appwidget'
import { forget } from './bits'
import { dialog, foot, row, toggle } from './dialog'
import { onSubmit } from './gate'
import { part, pick, section } from './parts'
import { draw, loadApps } from './router'
import type { AdminApp, Connection, Connector, Field, Metric } from './types'
import { $, $$, Html, err, html, ic, input, maybe, put, raw, toast, twice } from './ui'

let connectors: Connector[] | undefined
const alike: Record<string, string> = { forgejo: 'gitea', jellyseerr: 'seerr', overseerr: 'seerr' }
const guess = (a: AdminApp, l: Connector[]) => {
  const names = [a.icon, a.name.toLowerCase().replaceAll(' ', '-')].map(n => alike[n] ?? n)
  return l.find(k => names.some(n => n.startsWith(k.kind)))?.kind ?? 'custom'
}
const formats: [string, string][] = [
  ['', 'Number or text'],
  ['%', 'Percent'],
  ['B', 'Bytes'],
  ['B/s', 'Bytes per second'],
  ['b/s', 'Bits per second'],
  ['s', 'Seconds'],
  ['ms', 'Milliseconds'],
  ['°', 'Degrees'],
]

/** An app's Widgets tab: how the server reads its values, and which there are. */
export async function widgetTab(el: HTMLElement, app: AdminApp) {
  const url = `/api/apps/${app.id}/connection`
  const [list, saved] = await Promise.all([
    connectors ?? api<Connector[]>('GET', '/api/connectors'),
    api<{ connection: Connection; values: Metric[] | null; problem?: string }>('GET', url).catch((e: unknown) => {
      if (e instanceof Failure && e.status === 404) return null
      throw e
    }),
  ])
  connectors = list
  const had = saved?.connection
  const c: Connection = had ?? { kind: guess(app, list), address: app.url, user: '', insecure: false, auth: 'bearer', header: '', fields: [] }
  const values = saved?.values ?? [],
    own = (id: string) => had?.fields.findIndex(f => f.id === id) ?? -1
  put(
    el,
    html`${
      had &&
      section(
        'Values',
        [
          ...values.map(
            m => html`<div class="row"><span><b>${m.name}</b><small>${brief(m).slice(0, 90)}</small></span>${own(m.id) >= 0 && remove(m.id, m.name)}</div>`,
          ),
          // One that no longer answers can still be removed.
          ...had.fields
            .filter(f => !values.some(m => m.id === f.id))
            .map(f => html`<div class="row"><span><b>${f.name}</b><small>Not available</small></span>${remove(f.id, f.name)}</div>`),
        ],
        saved.problem ?? 'No values yet',
        html`<button class="btn" id="addvalue">${ic('plus')}Add value</button>`,
        'Each one can be a widget.',
      )
    }${part(
      'Connection',
      html`<form>${err}<label class="f">Type${pick(
        'kind',
        list.map(k => [k.kind, k.name]),
        c.kind,
      )}</label>
      <label class="f">Address<input class="in" name="address" type="url" value="${c.address}" required autocomplete="off"></label><label class="f" id="how">Sign-in${pick(
        'auth',
        [
          ['', 'None'],
          ['bearer', 'Bearer token'],
          ['basic', 'Username and password'],
          ['header', 'Header'],
          ['query', 'URL parameter'],
        ],
        c.auth,
      )}</label><div id="keys"></div>
      <div class="rows">${toggle('insecure', c.insecure, 'Allow self-signed certificate')}</div><div class="acts"><button class="btn pri">${had ? 'Save changes' : 'Connect'}</button></div></form>`,
      `Everyone who can open ${app.name} can add its widgets. Only app managers see what other people are doing.`,
    )}${had && part('Disconnect', row('Disconnect app', 'Deletes the saved credentials.', html`<button class="btn danger" id="off">Disconnect</button>`))}`,
  )
  const form = $<HTMLFormElement>('form', el),
    kind = $<HTMLSelectElement>('[name=kind]', form),
    how = $<HTMLSelectElement>('[name=auth]', form)
  const text = (name: string, label: string, value: string, more: Html | string = '') =>
    html`<label class="f">${label}<input class="in" name="${name}" value="${value}" required autocomplete="off">${more}</label>`
  const keys = () => {
    const k = list.find(k => k.kind === kind.value)!,
      custom = k.kind === 'custom',
      auth = how.value,
      user = custom ? auth === 'basic' : k.user,
      kept = had?.kind === k.kind
    $('#how', form).hidden = !custom
    put(
      $('#keys', form),
      html`${custom && (auth === 'header' || auth === 'query') && text('header', auth === 'header' ? 'Header name' : 'Parameter name', c.header)}
      ${user && html`<label class="f">Username<input class="in" name="user" value="${c.user}" ${!k.open && raw('required')} autocomplete="off"></label>`}
      ${(!custom || auth) && html`<label class="f">${custom ? (auth === 'basic' ? 'Password' : 'Key') : k.key}<input class="in" name="secret" type="password" placeholder="${kept ? 'Saved' : k.like}" ${!kept && !(k.open && !custom) && raw('required')} autocomplete="new-password">${k.hint && html`<small class="mut">${k.hint}</small>`}</label>`}`,
    )
  }
  keys()
  kind.onchange = how.onchange = keys
  const again = async (note: string) => {
    forget(`/api/apps/${app.id}/stats`)
    await loadApps()
    await draw()
    toast(note)
  }
  onSubmit(form, async () => {
    const v = (name: string) => maybe<HTMLInputElement>(`[name=${name}]`, form)?.value ?? ''
    await api('PUT', url, {
      kind: kind.value,
      address: v('address'),
      user: v('user'),
      secret: v('secret'),
      auth: kind.value === 'custom' ? how.value : '',
      header: v('header'),
      insecure: input(form, 'insecure').checked,
    })
    await again('Connected')
  })
  twice(maybe('#off', el), 'Confirm disconnect', b =>
    attempt(b, async () => {
      await api('DELETE', url)
      await again('Disconnected')
    }),
  )
  if (!had) return
  const save = (fields: Field[]) => api('PUT', `/api/apps/${app.id}/fields`, { fields })
  $('#addvalue', el).onclick = () =>
    addValue(app, async f => {
      await save([...had.fields, f])
      await again('Value added')
    })
  $$<HTMLButtonElement>('[data-remove]', el).forEach(b =>
    twice(b, 'Remove value?', () =>
      attempt(b, async () => {
        await save(had.fields.filter(f => f.id !== b.dataset.remove))
        await again('Value removed')
      }),
    ),
  )
}
const remove = (id: string, name: string) => html`<button class="btn" data-remove="${id}" aria-label="Remove ${name}">Remove</button>`

const escaped = (key: string) => key.replace(/[\\.[\]*#@]/g, '\\$&')
const step = (path: string, key: string) => (path ? path + '.' + key : key)

/** An API's answer, with everything that can be chosen as a button. */
function tree(v: unknown, path: string, name: string, depth = 0): Html {
  const leaf = (pick: string, label: string, value: string) =>
    html`<button type="button" class="leaf" data-pick="${pick}" data-name="${name}" aria-pressed="false"><span>${label}</span><span class="mut">${value.slice(0, 120)}</span></button>`
  if (v === null || typeof v !== 'object') return leaf(path, name || 'Value', v === null ? 'Empty' : String(v))
  const list = Array.isArray(v),
    entries = Object.entries(v)
  const kids = entries.slice(0, list ? 10 : 100)
  return html`<details ${depth < 2 && raw('open')}><summary>${name || 'Answer'} <span class="mut">${entries.length === 1 ? '1 item' : entries.length + ' items'}</span></summary><div>
    ${list && leaf(step(path, '#'), 'Number of items', String(entries.length))}${list && entries.length > 1 && path && leaf(path, v.every(x => typeof x === 'number') ? 'All, as a graph' : 'All, as a list', '')}
    ${depth < 6 && kids.map(([k, x]) => tree(x, step(path, list ? k : escaped(k)), list ? `${name || 'Item'} ${Number(k) + 1}` : k, depth + 1))}</div></details>`
}

function addValue(app: AdminApp, done: (f: Field) => Promise<unknown>) {
  const d = dialog(
    'Add value',
    html`<form id="tryit"><label class="f">API path<span class="where"><input class="in" name="path" placeholder="/api/stats" required autocomplete="off" spellcheck="false"><button class="btn">Load</button></span></label></form>
    <form id="chosen">${err}<div class="tree" role="group" aria-label="Value" hidden></div><div id="about" class="pair" hidden><label class="f">Name<input class="in" name="name" maxlength="40" required autocomplete="off"></label><label class="f">Format${pick('unit', formats, '')}</label></div>
    ${foot(html`<button class="btn pri" disabled>Add value</button>`)}</form>`,
  )
  const ask = $<HTMLFormElement>('#tryit', d),
    form = $<HTMLFormElement>('#chosen', d),
    box = $('.tree', d),
    go = $<HTMLButtonElement>('.btn.pri', form),
    wrong = $('.err', form)
  let path = '',
    chosen: string | undefined
  ask.onsubmit = e => {
    e.preventDefault()
    void attempt(
      $<HTMLButtonElement>('.btn', ask),
      async () => {
        wrong.hidden = true
        const at = input(ask, 'path').value.trim(),
          { answer } = await api<{ answer: unknown }>('POST', `/api/apps/${app.id}/connection/try`, { path: at })
        path = at
        chosen = undefined
        go.disabled = true
        $('#about', d).hidden = true
        put(box, tree(answer, '', ''))
        box.hidden = false
      },
      wrong,
    )
  }
  box.onclick = e => {
    const b = (e.target as Element).closest<HTMLElement>('[data-pick]')
    if (!b) return
    chosen = b.dataset.pick
    $$('[data-pick]', box).forEach(x => x.setAttribute('aria-pressed', String(x === b)))
    $('#about', d).hidden = false
    go.disabled = false
    const words = (b.dataset.name || '')
      .replace(/[_-]+/g, ' ')
      .replace(/([a-z])([A-Z])/g, '$1 $2')
      .toLowerCase()
    input(form, 'name').value = (words.charAt(0).toUpperCase() + words.slice(1)).slice(0, 40)
  }
  onSubmit(form, async () => {
    if (chosen === undefined) throw new Error('Choose a value.')
    const id = 'x' + [...crypto.getRandomValues(new Uint8Array(6))].map(n => n.toString(16).padStart(2, '0')).join('')
    await done({ id, name: input(form, 'name').value.trim(), path, pick: chosen, unit: $<HTMLSelectElement>('[name=unit]', form).value })
    d.close()
  })
}
