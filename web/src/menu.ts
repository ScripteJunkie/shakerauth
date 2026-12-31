import { roleName } from './data'
import { look } from './look'
import { allowed, signOut } from './shell'
import { user } from './state'
import { $, avatar, html, ic, put, known } from './ui'

/** The launcher's menu. Put the button in the page, then call wireMenu(). */
export const menuButton = () => html`<button class="avbtn" popovertarget="menu" aria-label="Account menu">${avatar(user().username)}</button>`

export function wireMenu() {
  const me = user(),
    m = $('#menu')
  put(
    m,
    html`<div class="who">${avatar(me.username)}<span class="two"><b>${known(me)}</b><small class="mut">${me.username}</small></span>${me.role !== 'member' && html`<span class="pill">${roleName(me.role)}</span>`}</div>
    <div class="mis">${look.hideSearch && html`<button class="nav" id="menusearch">${ic('search')}Search</button>`}<a class="nav" href="/account" data-nav>${ic('user')}Account</a><a class="nav" href="/account/appearance" data-nav>${ic('palette')}Appearance</a><a class="nav" href="/account/preferences" data-nav>${ic('sliders')}Preferences</a>
    ${allowed()[0] && html`<a class="nav" href="${allowed()[0]![0]}" data-nav>${ic('shield')}Admin</a>`}</div>
    <div class="mis"><button class="nav" id="bye">${ic('out')}Sign out</button></div>`,
  )
  // Open under the avatar, wherever it is by then.
  m.onbeforetoggle = e => {
    if (e.newState !== 'open') return
    const r = $('.avbtn').getBoundingClientRect(),
      { style, clientWidth } = document.documentElement
    style.setProperty('--menutop', Math.max(12, r.bottom + 10) + 'px')
    style.setProperty('--menuright', Math.max(12, clientWidth - r.right) + 'px')
  }
  $('#bye').onclick = signOut
}
