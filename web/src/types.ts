// What the server sends. Keep in step with internal/server and internal/store.

export interface Look {
  wallpaper: string
  dim: number
  blur: number
  size: number
  view: 'cards' | 'icons'
  theme: '' | 'light' | 'dark'
  hideClock: boolean
  /** The launcher's search box. The shortcut and the account menu still open search. */
  hideSearch: boolean
  /** The names under icons. Cards always have theirs. */
  hideNames: boolean
  clock: Clock
  rev: number
  /** Open apps in a new tab. */
  newTab: boolean
  /** Empty for what the browser uses. */
  hours: '' | '12' | '24'
  /** Celsius or Fahrenheit, and what goes with each. Empty for what the browser uses. */
  units: '' | 'c' | 'f'
  /** Has answered whether to add a passkey. */
  asked: boolean
}

/** The launcher's own clock. Empty is the default. */
export interface Clock {
  style: '' | 'outline' | 'glass' | 'dots'
  weight: number
  round: number
  size: number
  /** A hex color, or auto to go with the wallpaper. */
  color: string
  date: '' | 'above' | 'none'
  font: '' | 'serif'
}

export type Role = 'admin' | 'apps' | 'people' | 'member'
export interface Can {
  apps: boolean
  people: boolean
  settings: boolean
}

export interface Me {
  username: string
  /** The first and last name together. */
  name: string
  first: string
  last: string
  /** Shown instead of their name, or empty. */
  nickname: string
  role: Role
  can: Can
  enrolled: boolean
  needsCode: boolean
  codeRequired: boolean
  passkey: boolean
  password: boolean
  code: boolean
  prefs: Partial<Look>
  layout: Slot[]
}

export interface Widget {
  kind: 'clock' | 'calendar' | 'weather' | 'note' | 'countdown' | 'progress' | 'status' | 'app' | 'moon' | 'tracker' | 'timer'
  size: 'small' | 'medium'
  /** Clock: a time zone, or nothing for this device's. */
  zone?: string
  /** A note, or what a countdown is to. */
  text?: string
  place?: string
  lat?: number
  lon?: number
  /** Weather where this device is. */
  here?: boolean
  date?: string
  span?: 'year' | 'month' | 'day'
  app?: number
  /** App: which of its values, or nothing for an overview. */
  stat?: string
  /** Empty for the widget's own. */
  color?: string
  /** Which of its kind's faces, or nothing for the first. */
  style?: string
  /** World clock: its cities. */
  zones?: string[]
  names?: string[]
  /** Countdown: the day it was made. */
  from?: string
  /** Tracker: what's counted, how many a day, and how many on each date. */
  unit?: string
  goal?: number
  log?: Record<string, number>
  /** Timer: how long, and in milliseconds when it's done or, while paused, what's left. */
  minutes?: number
  ends?: number
  left?: number
  /** In the gallery only: show made up values when there are none. */
  sample?: boolean
}

/** One place on the launcher: an app, a folder when it has a name, or a widget. */
export interface Slot {
  folder: string
  apps: number[]
  widget?: Widget
  /** Its column and row, for each way of showing the launcher it was arranged in: `cards4` is cards, four across. */
  at?: Record<string, [number, number]>
}

/** A kind of app that widgets can read. */
export interface Connector {
  kind: string
  name: string
  key: string
  hint: string
  like?: string
  user: boolean
  open: boolean
}
export interface Connection {
  kind: string
  address: string
  user: string
  insecure: boolean
  auth: '' | 'bearer' | 'basic' | 'header' | 'query'
  header: string
  fields: Field[]
}
/** A value someone chose from an app's API. */
export interface Field {
  id: string
  name: string
  path: string
  pick: string
  unit: string
}
/** One value of an app. */
export interface Metric {
  id: string
  name: string
  type: 'number' | 'text' | 'list' | 'series'
  value?: number
  of?: number
  unit?: string
  text?: string
  items?: { name: string; value?: number; text?: string; up?: boolean }[]
  points?: number[]
}

export interface Forecast {
  now: number
  code: number
  day: boolean
  /** `chance` of rain in percent, `rain` in mm, `uv` the highest index of the day. */
  days: { date: string; code: number; high: number; low: number; chance: number; rain: number; uv: number }[]
  /** The next 24, starting with this one. */
  hours: { hour: number; temp: number; chance: number; rain: number; code: number; day: boolean }[]
  /** Seconds from UTC there. */
  offset: number
  /** The time zone there, such as Europe/Berlin. */
  zone: string
  sunrise: string
  sunset: string
  wind: number
  gusts: number
  from: number
  feels: number
  /** Percent. */
  humid: number
  /** The closest town. */
  near: string
}

export interface Place {
  place: string
  in: string
  lat: number
  lon: number
}

export interface State {
  setup: boolean
  url: string
  user?: Me
  /** Whose session expired here. Not sent after signing out. */
  renew?: { username: string; prefs: Partial<Look> }
  /** Reset links can be sent. */
  canReset?: boolean
  /** People can sign in with a link by email. */
  emailLinks?: boolean
  /** Ways to sign in that an admin set up, such as google. */
  providers?: string[]
  /** This device has a passkey that works here. */
  passkeyHere?: boolean
  /** Who signed in here last, if an admin wants that kept. */
  last?: string
  icons?: string[]
  version?: string
}

/** The parts of an app that decide how its icon looks. */
export interface Badge {
  name: string
  /** A built-in logo's name, `glyph:<lucide name>` or `image:<id>`. */
  icon: string
  color: string
  glyph?: string
}

export interface App extends Badge {
  id: number
  url: string
  category: string
  /** How it signs people in, if that's set up. */
  sso: '' | 'oidc' | 'saml' | 'proxy'
  /** The kind of its connection, when it has a widget of its own. */
  data?: string
  /** A link they added themselves. */
  own?: boolean
}

/** An app as managers see it, with the ids of who it is assigned to. */
export interface AdminApp extends App {
  groups: number[]
  people: number[]
}

export interface SamlApp {
  entityId: string
  addresses: string[]
  /** What the app knows people by. */
  nameId: 'username' | 'email' | 'id'
}

export interface Client {
  clientId: string
  redirects: string[]
  secret?: string
}

export interface Person {
  id: number
  username: string
  /** The first and last name together. */
  name: string
  first: string
  last: string
  nickname: string
  email: string
  emailVerified: boolean
  phone: string
  phoneVerified: boolean
  role: Role
  disabled: boolean
  requireCode: boolean
  passkeys: number
  password: boolean
  code: boolean
  lastLogin: number
  inviteExpiry: number
  /** Custom groups only. */
  groups: number[]
  /** Assigned directly, not through a group. */
  apps: number[]
}

export interface People {
  people: Person[]
  you: number
  requireCode: boolean
  canEmail: boolean
  canText: boolean
}

export interface Group {
  id: number
  key: string
  name: string
  description: string
  builtin: boolean
  people: number[]
  apps: number[]
}

export interface Link {
  link: string
  expires: number
}

/** An email address or phone number. */
export interface Contact {
  address: string
  verified: boolean
  /** Sign-in codes go here. */
  codes: boolean
  /** Messages like this can be sent. */
  canSend: boolean
}

/** A way to prove who you are a second time. */
export interface Proof {
  method: 'app' | 'email' | 'phone' | 'backup'
  to?: string
}
export interface SignedIn {
  /** There is a second step. */
  code?: boolean
  methods?: Proof[]
  /** They came to choose a new password. */
  reset?: boolean
  /** They were already signed in, and connected an account. */
  connected?: boolean
}
/** New backup codes, if any were made. */
export interface Backup {
  backup?: string[]
}
/** Google or GitHub, as an admin set it up. */
export interface Provider {
  clientId: string
}

export interface Mail {
  host: string
  port: number
  security: '' | 'starttls' | 'tls' | 'none'
  username: string
  from: string
  insecure: boolean
}
export interface Texts {
  kind: 'twilio' | 'webhook'
  sid: string
  from: string
  url: string
  header: string
}
export interface Settings {
  requireCode: boolean
  emailLinks: boolean
  messageCodes: boolean
  rememberUsername: boolean
  providers: { google?: Provider; github?: Provider }
  mail: Mail | null
  texts: Texts | null
}

export interface Account {
  email: Contact
  phone: Contact
  messageCodes: boolean
  passkeys: { id: string; name: string; created: number; lastUsed: number }[]
  /** The one on this device, once it was made or used here. */
  passkeyHere: string
  password: boolean
  code: boolean
  codeRequired: boolean
  /** Any second step: an authenticator app, or codes by email or text. */
  secondStep: boolean
  /** How many are left. */
  backupCodes: number
  links: { provider: string; name: string; created: number; lastUsed: number }[]
  sessions: { created: number; lastSeen: number; ip: string; agent: string; current: boolean }[]
}

export interface Event {
  at: number
  who: string
  ok: boolean
  method: string
  detail: string
  ip: string
  agent: string
}

export interface NewCode {
  secret: string
  qr: string
}
