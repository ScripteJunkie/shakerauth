import { api, Failure } from './api'
import { state, user } from './state'
import type { AdminApp, Group, People, Person, Role } from './types'

/** Every app, person and group, for pages that show how they connect. */
export interface Directory extends People {
  apps: AdminApp[]
  groups: Group[]
}
/** How many there were last time, for the sidebar. */
export let counts: Record<string, number> = {}
export async function directory(): Promise<Directory> {
  const [apps, people, groups] = await Promise.all([
    api<AdminApp[]>('GET', '/api/admin/apps'),
    api<People>('GET', '/api/people'),
    api<Group[]>('GET', '/api/groups'),
  ])
  counts = { apps: apps.length, people: people.people.length, groups: groups.length }
  return { ...people, apps, groups }
}

/** The one the address asks for. */
export function wanted<T extends { id: number }>(list: T[], id: number, what: string): T {
  const x = list.find(x => x.id === id)
  if (!x) throw new Failure(`This ${what} doesn't exist or was deleted.`, 404)
  return x
}
export const pickById = <T extends { id: number }>(list: T[], ids: number[]) => list.filter(x => ids.includes(x.id))

/** Why someone can open an app: the groups that give it to them, and whether it's assigned to them directly. */
export const access = (d: Directory, p: Person) =>
  d.apps
    .map(app => ({ app, via: d.groups.filter(g => app.groups.includes(g.id) && g.people.includes(p.id)), direct: app.people.includes(p.id) }))
    .filter(x => x.direct || x.via.length)

/** Only admins can change someone who has a role, and People managers can't change themselves. */
export const canEdit = (p: Person) => user().can.settings || (p.role === 'member' && p.username !== state.me?.username)

export const roles: [Role, string, string][] = [
  ['member', 'Member', 'Opens assigned apps'],
  ['apps', 'App manager', 'Manages apps, single sign-on and app assignments'],
  ['people', 'People manager', 'Manages members and groups'],
  ['admin', 'Admin', 'Manages everything, including roles and settings'],
]
export const roleName = (r: Role) => roles.find(x => x[0] === r)?.[1] ?? r
export const plural = (n: number, one: string, many = one + 's') => `${n} ${n === 1 ? one : many}`
