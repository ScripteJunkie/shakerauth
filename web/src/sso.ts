import { api, attempt } from './api'
import { copyable, row, wireCopy } from './dialog'
import { onSubmit } from './gate'
import { part, pick } from './parts'
import { draw, loadApps } from './router'
import { state } from './state'
import type { AdminApp, Client, SamlApp } from './types'
import { $, err, html, ic, input, maybe, put, toast, twice } from './ui'

const isProxmox = (a: AdminApp) => a.icon === 'proxmox'
const origin = (u: string) => {
  try {
    return new URL(u).origin
  } catch {
    return ''
  }
}
export const ssoKinds = { oidc: 'OpenID Connect', saml: 'SAML', proxy: 'Reverse proxy' }
const about = {
  oidc: 'For apps that support OpenID Connect, also called OIDC or OAuth.',
  saml: 'For apps that support SAML 2.0.',
  proxy: 'For apps with no single sign-on. Your reverse proxy only lets in people who can open the app.',
}
type Kind = keyof typeof ssoKinds

const linesOf = (f: HTMLFormElement, name: string) => $<HTMLTextAreaElement>(`[name=${name}]`, f).value.split('\n')
const area = (label: string, name: string, list: string[], note: string) =>
  html`<label class="f">${label}<textarea class="in" name="${name}" rows="4" spellcheck="false" autocapitalize="none" required>${list.join('\n')}</textarea>
  <small class="mut">${note}</small></label>`

const redirectField = (a: AdminApp, list: string[]) =>
  isProxmox(a)
    ? area('Proxmox URLs', 'redirects', list, 'One per line, including the port. Add each node you sign in to.')
    : area('Redirect URLs', 'redirects', list, 'One per line. Also called callback URLs.')
const samlFields = (
  s: SamlApp,
) => html`<button type="button" class="btn" id="meta">${ic('upload')}Import metadata</button><input type="file" accept=".xml,text/xml" hidden>
  <label class="f">Entity ID<input class="in" name="entityId" value="${s.entityId}" required autocomplete="off" spellcheck="false" autocapitalize="none"><small class="mut">Also called the issuer or audience.</small></label>
  ${area('ACS URLs', 'addresses', s.addresses, 'One per line. Also called assertion consumer service or reply URLs.')}
  <label class="f">Name ID${pick(
    'nameId',
    [
      ['username', 'Username'],
      ['email', 'Email'],
      ['id', 'Unique ID that never changes'],
    ],
    s.nameId,
  )}<small class="mut">What the app knows people by.</small></label>`
const addressField = (url: string) =>
  html`<label class="f">Address<input class="in" name="address" type="url" value="${url}" required autocomplete="off"><small class="mut">Where people open the app.</small></label>`

const typed: Record<Kind, (f: HTMLFormElement) => object> = {
  oidc: f => ({ redirects: linesOf(f, 'redirects') }),
  saml: f => ({ entityId: input(f, 'entityId').value, addresses: linesOf(f, 'addresses'), nameId: $<HTMLSelectElement>('[name=nameId]', f).value }),
  proxy: f => ({ address: input(f, 'address').value }),
}

/** Fills in the fields from the app's own metadata file. It's read here and not sent anywhere. */
function wireMetadata(f: HTMLFormElement) {
  const file = maybe<HTMLInputElement>('[type=file]', f)
  if (!file) return
  $('#meta', f).onclick = () => file.click()
  file.onchange = async () => {
    const doc = new DOMParser().parseFromString((await file.files?.[0]?.text()) ?? '', 'text/xml'),
      ns = 'urn:oasis:names:tc:SAML:2.0:metadata',
      id = doc.getElementsByTagNameNS(ns, 'EntityDescriptor')[0]?.getAttribute('entityID'),
      urls = [...doc.getElementsByTagNameNS(ns, 'AssertionConsumerService')]
        .filter(x => x.getAttribute('Binding')?.endsWith(':HTTP-POST'))
        .sort((a, b) => Number(b.getAttribute('isDefault') === 'true') - Number(a.getAttribute('isDefault') === 'true'))
        .map(x => x.getAttribute('Location') ?? '')
    file.value = ''
    if (!id || !urls.length) return toast("That isn't an app's SAML metadata")
    input(f, 'entityId').value = id
    $<HTMLTextAreaElement>('[name=addresses]', f).value = urls.join('\n')
    toast('Imported')
  }
}

const localOnly = () =>
  /^http:\/\/localhost\b/.test(state.publicURL) &&
  html`<p class="tip">Other machines can't reach ${state.publicURL}. Set SHAKER_URL to an HTTPS address before connecting them.</p>`

export async function ssoTab(el: HTMLElement, app: AdminApp) {
  const url = `/api/apps/${app.id}/sso`
  if (app.sso === 'oidc') return enabled(el, app, await api<Client>('GET', url))
  if (app.sso === 'saml') return saml(el, app, await api<SamlApp>('GET', url))
  if (app.sso === 'proxy') return proxy(el, app, (await api<{ address: string }>('GET', url)).address)
  put(
    el,
    html`${localOnly()}${part('Set up single sign-on', html`<form>${err}<label class="f">Type${pick('type', Object.entries(ssoKinds), 'oidc')}<small class="mut" id="about"></small></label><div id="how"></div><div class="acts"><button class="btn pri">Enable</button></div></form>`, `People sign in to ${app.name} with ShakerAuth.`)}`,
  )
  const form = $<HTMLFormElement>('form', el),
    type = $<HTMLSelectElement>('[name=type]', el)
  const fields = () => {
    const k = type.value as Kind
    $('#about', el).textContent = about[k]
    put(
      $('#how', el),
      k === 'oidc'
        ? redirectField(app, isProxmox(app) ? [origin(app.url)] : [])
        : k === 'saml'
          ? samlFields({ entityId: '', addresses: [], nameId: 'username' })
          : addressField(origin(app.url)),
    )
    wireMetadata(form)
  }
  type.onchange = fields
  fields()
  onSubmit(form, async f => {
    const k = type.value as Kind
    const made = await api<Client>('POST', url, { type: k, ...typed[k](f) })
    await loadApps()
    if (k === 'oidc') enabled(el, app, made, 'new')
    else await draw()
    $('#view').scrollTop = 0
  })
}

const disableRow = (app: AdminApp, text = `${app.name} can't sign people in until you set it up again.`) =>
  row('Disable single sign-on', text, html`<button class="btn danger" id="off">Disable</button>`)
const wireDisable = (el: HTMLElement, app: AdminApp) =>
  twice($('#off', el), 'Confirm disable', b =>
    attempt(b, async () => {
      await api('DELETE', `/api/apps/${app.id}/sso`)
      await loadApps()
      await draw()
      toast('Single sign-on disabled')
    }),
  )

function saml(el: HTMLElement, app: AdminApp, s: SamlApp) {
  const url = state.publicURL
  put(
    el,
    html`${localOnly()}${part(
      'Connection',
      html`${copyable('Entity ID and metadata URL', url + '/saml/metadata')}${copyable('Sign-in URL', url + '/saml/sso')}
      <p class="mut">Attributes: <code>username</code>, <code>email</code>, <code>name</code>, <code>given_name</code>, <code>family_name</code>, <code>nickname</code> and <code>groups</code>.</p>
      ${row('Metadata', 'Has everything the app needs, for apps that can import it.', html`<a class="btn" href="/saml/metadata" download>Download</a>`)}
      ${row('Certificate', 'Apps check sign-ins with it.', html`<a class="btn" href="/saml/certificate" download>Download</a>`)}`,
    )}
    ${part(app.name, html`<form>${err}${samlFields(s)}<div class="acts"><button class="btn pri">Save changes</button></div></form>`)}
    ${part('Manage', disableRow(app))}`,
  )
  wireCopy(el)
  const form = $<HTMLFormElement>('form', el)
  wireMetadata(form)
  onSubmit(form, async f => {
    await api('PUT', `/api/apps/${app.id}/sso`, typed.saml(f))
    toast('Saved')
  })
  wireDisable(el, app)
}

const configs: Record<string, (host: string, address: string) => string> = {
  nginx: (host, address) => `# In the app's server block
auth_request /.shakerauth/check;
auth_request_set $shaker_user $upstream_http_remote_user;
auth_request_set $shaker_name $upstream_http_remote_name;
auth_request_set $shaker_email $upstream_http_remote_email;
auth_request_set $shaker_groups $upstream_http_remote_groups;
error_page 401 = @shakerauth;

location @shakerauth {
    return 302 ${address}/.shakerauth/start?to=$request_uri;
}
location /.shakerauth/ {
    auth_request off;
    proxy_pass http://shakerauth:8080;
    proxy_pass_request_body off;
    proxy_set_header Content-Length "";
    proxy_set_header Host ${host};
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
}
# Any other location needs these Remote- lines too, or visitors could make up their own.
location / {
    proxy_pass http://your-app:3000;
    proxy_set_header Host $host;
    proxy_set_header Remote-User $shaker_user;
    proxy_set_header Remote-Name $shaker_name;
    proxy_set_header Remote-Email $shaker_email;
    proxy_set_header Remote-Groups $shaker_groups;
}`,
  Caddy: (_, address) => `${address} {
    handle /.shakerauth/* {
        reverse_proxy shakerauth:8080
    }
    route {
        # Visitors can't make up their own.
        request_header -Remote-*
        request_header -Remote_*
        forward_auth shakerauth:8080 {
            uri /.shakerauth/forward
            copy_headers Remote-User Remote-Name Remote-Email Remote-Groups
        }
        reverse_proxy your-app:3000
    }
}`,
  Traefik: host => `# Dynamic configuration
http:
  middlewares:
    # Visitors can't make up their own.
    shakerauth-clean:
      headers:
        customRequestHeaders: { Remote_User: '', Remote_Name: '', Remote_Email: '', Remote_Groups: '' }
    shakerauth:
      forwardAuth:
        address: http://shakerauth:8080/.shakerauth/forward
        authResponseHeaders: [Remote-User, Remote-Name, Remote-Email, Remote-Groups]
  routers:
    your-app:
      rule: Host(\`${host.replace(/:\d+$/, '')}\`)
      middlewares: [shakerauth-clean, shakerauth]
      service: your-app
    your-app-signin:
      rule: Host(\`${host.replace(/:\d+$/, '')}\`) && PathPrefix(\`/.shakerauth/\`)
      service: shakerauth
  services:
    your-app:
      loadBalancer: { servers: [{ url: http://your-app:3000 }] }
    shakerauth:
      loadBalancer: { servers: [{ url: http://shakerauth:8080 }] }`,
}

function proxy(el: HTMLElement, app: AdminApp, address: string) {
  put(
    el,
    html`${localOnly()}${part(
      'Reverse proxy',
      html`<label class="f">Software${pick(
        'proxy',
        Object.keys(configs).map(k => [k, k]),
        'nginx',
      )}</label><div id="config"></div>
      <p class="tip">Make sure people can only reach ${app.name} through the proxy. Anyone who can open it directly skips the sign-in.</p>`,
      html`Replace <code>shakerauth:8080</code> and <code>your-app:3000</code> with their addresses on your network.`,
    )}
    ${part('Address', html`<form>${err}${addressField(address)}<div class="acts"><button class="btn pri">Save changes</button></div></form>`)}
    ${part('Manage', disableRow(app, `Take the settings out of your proxy first, or nobody can open ${app.name}.`))}`,
  )
  const which = $<HTMLSelectElement>('[name=proxy]', el)
  const show = () => {
    put($('#config', el), copyable('Configuration', configs[which.value]!(new URL(address).host, address)))
    wireCopy($('#config', el))
  }
  which.onchange = show
  show()
  onSubmit($<HTMLFormElement>('form', el), async f => {
    address = (await api<{ address: string }>('PUT', `/api/apps/${app.id}/sso`, typed.proxy(f))).address
    input(f, 'address').value = address
    show()
    toast('Saved')
  })
  wireDisable(el, app)
}

/** The secret is only in `c` right after it's made: the server keeps just a hash of it. */
function enabled(el: HTMLElement, app: AdminApp, c: Client, fresh?: 'new' | 'replaced') {
  put(
    el,
    html`${c.secret && secret(app, c, c.secret, fresh === 'replaced')}${localOnly()}
    ${part(
      'Connection',
      html`${copyable('Issuer URL', state.publicURL)}${copyable('Client ID', c.clientId)}${copyable('Scopes', 'openid profile groups')}
    <p class="mut">Usernames are in <code>preferred_username</code>. <code>groups</code> has the key of each group someone is in, and <code>admins</code> for admins.</p>`,
    )}
    ${part(isProxmox(app) ? 'Addresses' : 'Redirects', html`<form>${err}${redirectField(app, c.redirects)}<div class="acts"><button class="btn pri">Save changes</button></div></form>`)}
    ${part(
      'Manage',
      html`${row('Client secret', 'The current secret stops working when you replace it.', html`<button class="btn" id="ns">Replace</button>`)}
    ${disableRow(app)}`,
    )}`,
  )
  wireCopy(el)
  const ok = maybe('#ok', el)
  if (ok) ok.onclick = () => draw()
  onSubmit($<HTMLFormElement>('form', el), async f => {
    await api('PUT', `/api/apps/${app.id}/sso`, typed.oidc(f))
    toast('Saved')
  })
  twice($('#ns', el), 'Confirm replace', b =>
    attempt(b, async () => {
      const { secret } = await api<{ secret: string }>('POST', `/api/apps/${app.id}/sso/secret`)
      enabled(el, app, { ...c, secret }, 'replaced')
      $('#view').scrollTop = 0
    }),
  )
  wireDisable(el, app)
}

function secret(app: AdminApp, c: Client, key: string, replaced: boolean) {
  const commands = replaced
    ? [`pveum realm modify shakerauth --client-key ${key}`]
    : [
        `pveum realm add shakerauth --type openid --issuer-url ${state.publicURL} --client-id ${c.clientId} --client-key ${key} --username-claim username --autocreate 1 --scopes "profile groups" --groups-claim groups --groups-overwrite 1`,
        'pveum group add admins-shakerauth',
        'pveum acl modify / --groups admins-shakerauth --roles Administrator',
      ]
  return html`<section class="box pad once" id="secret"><h2>Copy your client secret</h2><p class="lead">It won't be shown again.</p>
    ${
      isProxmox(app)
        ? html`${copyable(replaced ? 'Run this as root on one node' : 'Run these as root on one node', commands.join('\n'))}
      ${!replaced && html`<p class="mut">This adds ShakerAuth to the whole cluster and gives ShakerAuth admins full control. Then choose the <b>shakerauth</b> realm when you sign in to Proxmox. Accounts are created on first sign-in, and your root login keeps working. To give another group access, create a Proxmox group named with its key and <code>-shakerauth</code>.</p>`}`
        : copyable('Client secret', key)
    }<div class="acts"><button class="btn pri" id="ok">Done</button></div></section>`
}
