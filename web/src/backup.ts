import { api, attempt } from './api'
import { dialog, foot } from './dialog'
import { itile, named } from './parts'
import { draw } from './router'
import type { Account, Backup } from './types'
import { $, Html, html, maybe, toast, twice } from './ui'

// Backup codes, for when someone doesn't have their second step with them. They can only be seen when they're made.

export const backupRow = (a: Account): Html[] =>
  a.secondStep
    ? [
        html`<div class="row">${named(itile('note'), 'Backup codes', a.backupCodes ? `${a.backupCodes} left` : 'None')}<button class="btn" id="backup">${a.backupCodes ? 'Create new codes' : 'Create codes'}</button></div>`,
      ]
    : []

export function wireBackup(view: HTMLElement, a: Account) {
  const b = maybe<HTMLButtonElement>('#backup', view),
    make = (b: HTMLButtonElement) =>
      attempt(b, async () => {
        const { backup } = await api<Backup>('POST', '/api/account/code/backup')
        await draw()
        if (backup) showCodes(backup)
      })
  if (!b) return
  if (a.backupCodes) twice(b, 'Replace old codes?', make)
  else b.onclick = () => make(b)
}

export const codeList = (codes: string[]) =>
  html`<p class="lead">Each code works once. Keep them somewhere safe. You won't see them again.</p><ul class="codes">${codes.map(c => html`<li>${c}</li>`)}</ul>
  <div class="codeacts"><button type="button" class="btn" id="copycodes">Copy</button><button type="button" class="btn" id="savecodes">Download</button></div>`
export function wireCodeList(el: HTMLElement, codes: string[]) {
  $('#copycodes', el).onclick = async () => {
    try {
      await navigator.clipboard.writeText(codes.join('\n'))
      toast('Copied')
    } catch {
      toast("Couldn't copy. Select the codes instead.")
    }
  }
  $('#savecodes', el).onclick = () => {
    const a = document.createElement('a')
    a.href = URL.createObjectURL(
      new Blob([`ShakerAuth backup codes for ${location.host}\nEach code works once.\n\n${codes.join('\n')}\n`], { type: 'text/plain' }),
    )
    a.download = 'shakerauth-backup-codes.txt'
    a.click()
    setTimeout(() => URL.revokeObjectURL(a.href), 1000)
  }
}

export function showCodes(codes: string[]) {
  const d = dialog('Backup codes', html`${codeList(codes)}${foot(html`<button class="btn pri" id="ok">Done</button>`)}`)
  wireCodeList(d, codes)
  $('#ok', d).onclick = () => d.close()
}
