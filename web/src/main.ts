import './base.css'
import './launcher.css'
import './widgets.css'
import './expand.css'
import { said } from './api'
import { gate } from './gate'
import { paint } from './look'
import './pin'
import { draw, load } from './router'
import { $, html } from './ui'

try {
  await load()
  await draw()
} catch (e) {
  paint()
  gate(html`<h1>Can't connect</h1><p class="lead">${said(e)}</p><button class="btn pri" id="retry">Try again</button>`)
  $('#retry').onclick = () => location.reload()
}
