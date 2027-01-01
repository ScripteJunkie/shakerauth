<p align="center"><img src="web/static/logo.svg" width="110" alt=""></p>
<h1 align="center">ShakerAuth</h1>
<p align="center">Self-hosted single sign-on and app launcher for home labs.</p>

![The launcher: weather, a calendar, the Moon, apps and a CPU graph over a painting of the Andes](docs/home.jpg)

ShakerAuth is a single Go binary with a SQLite database. Run it with Docker, in a Proxmox LXC or on any Linux machine.

- **Launcher:** cards or icons over your own wallpaper, with search, folders, widgets, and light and dark themes.
- **Sign-in:** passwords, passkeys, Google and GitHub, and two-factor authentication that admins can require.
- **Single sign-on:** OpenID Connect and SAML. Apps that support neither can be protected through nginx, Caddy or Traefik.
- **Access:** assign apps to groups or people, with separate roles for managing apps and managing people.
- **People:** invite links, recovery links and per-person security settings.
- **Email and text messages (optional):** send invites, password resets, sign-in links and codes.
- **Activity:** a 90-day log of sign-ins and changes.

**Contents:** [Try it](#try-it) · [Proxmox LXC](#install-in-a-proxmox-lxc) · [Docker](#install-with-docker) · [Settings](#settings) · [Reverse proxy](#reverse-proxy) · [People and app access](#people-and-app-access) · [Google and GitHub sign-in](#google-and-github-sign-in) · [Email and text messages](#email-and-text-messages) · [Customizing the launcher](#customizing-the-launcher) · [Single sign-on](#single-sign-on) · [Command line](#command-line) · [Backups](#backups) · [Sign-in limits](#sign-in-limits) · [Sessions](#sessions) · [Upgrades](#upgrades) · [Development](#development)

## Try it

You need [Go](https://go.dev/dl/) 1.26 or newer.

    make run

Open http://localhost:8080 and enter the setup code printed in the terminal.

## Before you install

Choose a domain, such as `https://auth.example.com`, and point its DNS at your reverse proxy. Passkeys only work on the domain they were created on.

## Install in a Proxmox LXC

In the Proxmox host's shell:

    bash -c "$(curl -fsSL https://raw.githubusercontent.com/ScripteJunkie/shakerauth/main/deploy/proxmox.sh)"

It asks for your domain and a few settings, creates a Debian 13 container and prints the setup code. Then set up your [reverse proxy](#reverse-proxy).

**To upgrade,** run `shakerauth update` in the container.

To install your own build instead, run `make package` and copy `dist/shakerauth.tgz` and `deploy/proxmox.sh` to the host. Then run `bash proxmox.sh shakerauth.tgz`.

| | |
|---|---|
| Settings | `/etc/shakerauth.env` |
| Data | `/var/lib/shakerauth` |
| Logs | `journalctl -u shakerauth`, or `/var/log/shakerauth.log` on Alpine |
| Commands | `shakerauth-admin` |

### Manual installation

For any Linux machine with systemd, or Alpine. Skip step 1 if you already have one.

**1. Create the container.** In the Proxmox host's shell, with a free container ID and your own storage names:

    pveam update
    pveam available --section system | grep debian-13      # shows the exact template name
    pveam download local <template>
    pct create 120 local:vztmpl/<template> \
      --hostname shakerauth --unprivileged 1 --features nesting=1 \
      --cores 1 --memory 512 --rootfs local-lvm:4 \
      --net0 name=eth0,bridge=vmbr0,ip=dhcp --onboot 1 --start 1

Give it a fixed IP address, in `--net0` or on your router.

**2. Get ShakerAuth.** Download `shakerauth-linux-amd64.tgz` or `shakerauth-linux-arm64.tgz` from [Releases](https://github.com/ScripteJunkie/shakerauth/releases) and save it as `dist/shakerauth.tgz`, or build it:

    make package               # or: make package ARCH=arm64

**3. Copy it over.** A new container doesn't accept root passwords over SSH, so go through the Proxmox host:

    scp dist/shakerauth.tgz root@your-proxmox-host:
    ssh root@your-proxmox-host pct push 120 shakerauth.tgz /root/shakerauth.tgz

**4. Install it.** On the Proxmox host, run `pct enter 120`, then:

    cd /root && tar xzf shakerauth.tgz
    ./deploy/install.sh ./shakerauth https://auth.example.com

**5. Set up your [reverse proxy](#reverse-proxy)**, and put its address in `/etc/shakerauth.env`:

    SHAKER_TRUSTED_PROXIES=10.0.20.5

Then run `systemctl restart shakerauth`, or `rc-service shakerauth restart` on Alpine.

**6. Create your account.** Get the setup code, then open your address:

    journalctl -u shakerauth -n 20             # Alpine: tail -n 20 /var/log/shakerauth.log

**To upgrade,** run `shakerauth update`. For your own build, repeat steps 2 to 4 without the address: `./deploy/install.sh ./shakerauth`.

## Install with Docker

**1. Add your settings.** In this folder, create a file called `.env`:

    SHAKER_URL=https://auth.example.com
    SHAKER_TRUSTED_PROXIES=172.16.0.0/12

`172.16.0.0/12` covers Docker's usual networks. Use your proxy's own address if it's on another machine.

**2. Start it.**

    docker compose up -d --build

**3. Set up your [reverse proxy](#reverse-proxy)**, pointing at port 8080 on this machine. If the proxy is on another machine, add `SHAKER_BIND=0.0.0.0` to `.env`, and use a firewall so only the proxy can connect.

**4. Create your account.** Get the setup code, then open your address:

    docker compose logs shakerauth

**To upgrade,** get the new code and run `docker compose up -d --build` again. Your data is in the `data` volume.

Run only one instance per data folder, and don't store the data on NFS or SMB.

## Settings

| Variable | Default | What it does |
|---|---|---|
| `SHAKER_URL` | `http://localhost:8080` | Public address. Must be HTTPS with a domain name, except for localhost. Existing passkeys stop working if the domain changes. |
| `SHAKER_LISTEN` | `:8080` | Where the server listens |
| `SHAKER_DATA` | `./data` | Folder for the database and wallpapers |
| `SHAKER_TRUSTED_PROXIES` | none | Your reverse proxy's IP addresses or ranges, separated by commas |

## Reverse proxy

Any proxy works. It needs to:

- serve your domain over HTTPS and pass everything to port 8080
- set `X-Forwarded-For`
- allow uploads of up to 10 MB, for wallpapers

Set `SHAKER_TRUSTED_PROXIES` to the proxy's address, and make sure only the proxy can reach port 8080.

<details><summary>nginx example</summary>

    server {
        listen 443 ssl;
        server_name auth.example.com;
        ssl_certificate     /path/to/fullchain.pem;
        ssl_certificate_key /path/to/privkey.pem;
        client_max_body_size 10m;

        location / {
            proxy_pass http://10.0.20.10:8080;
            proxy_set_header Host $host;
            proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        }
    }

</details>
<details><summary>Caddy example</summary>

    auth.example.com {
        reverse_proxy 10.0.20.10:8080
    }

</details>

## People and app access

![The admin pages: a list of apps and who they're assigned to](docs/admin.jpg)

**Apps** are assigned to groups or people from their **Access** tab. New apps are assigned to Admins only. This controls the launcher and single sign-on. It doesn't block an app's own address unless you [protect the app](#apps-without-single-sign-on).

**Groups** assign apps to several people at once. **Everyone** and **Admins** are built in and managed automatically.

**People** are added in **Admin > People**. Each new person gets an invite link to set their own password.

**Roles:**

| Role | Can manage |
|---|---|
| Admin | Everything |
| App manager | Apps, single sign-on and app assignments |
| People manager | Groups and Members, including which groups they're in |
| Member | Only their own account |

Giving a member a role signs them out. If a people manager set up the account or made a link for it, its password, passkeys and connected accounts are also removed, and you get a new invite link.

ShakerAuth doesn't create or delete accounts inside your apps. Many apps, including Proxmox, create one at first sign-in.

### App icons

New apps get a matching logo from [Dashboard Icons](https://github.com/homarr-labs/dashboard-icons), or the site's own icon. You can also choose a logo or upload an image.

The server downloads each logo once and keeps it in the `logos` folder beside the database. To refresh a site's icon, select **Use site icon** again.

### Two-factor authentication and backup codes

People turn on two-factor authentication in **Account > Security**. Setting up an authenticator app also creates 10 single-use backup codes. **Create new codes** replaces them, and turning off two-factor authentication deletes them.

## Google and GitHub sign-in

Set these up in **Admin > Settings**, which shows the callback URL to copy: `SHAKER_URL` followed by `/signin/google` or `/signin/github`.

**Google**

1. In the [Google Cloud console](https://console.cloud.google.com/auth/clients), create or choose a project, and fill in the consent screen if asked. Only the `openid` and `email` scopes are used.
2. Create an OAuth client of the type **Web application** and add the callback URL under **Authorized redirect URIs**. Google requires HTTPS and a public domain ending, such as `.com`, except for `localhost`.
3. Copy the client ID and secret into **Admin > Settings > Google**. If the consent screen's publishing status is **Testing**, only the test users you list can sign in.

**GitHub**

1. In [GitHub developer settings](https://github.com/settings/developers), create an **OAuth app** with `SHAKER_URL` as the homepage and the callback URL as the **Authorization callback URL**.
2. Generate a client secret, and copy it with the client ID into **Admin > Settings > GitHub**.

Each person then connects their own account in **Account > Security**.

- Accounts are never created or matched by email address.
- Everyone keeps a password or passkey as well.
- Two-factor authentication still applies. Someone with only a passkey has to use it if two-factor authentication is required.
- The server needs to reach `oauth2.googleapis.com`, or `github.com` and `api.github.com`.

## Email and text messages

Optional. Without them, you copy invite and recovery links and send them yourself.

Email addresses and phone numbers have to be verified before they can be used for sign-in, password resets or codes.

Set these up in **Admin > Settings**, then choose **Send test**:

- **Email:** your provider's SMTP server, port, username and password. **Automatic** encryption uses TLS on port 465 and STARTTLS on any other. Choose **None** only for a mail server on a network you trust.
- **Text messages:** a [Twilio](https://www.twilio.com) account, or a webhook. The webhook gets a POST request with `{"to": "+15550101234", "message": "..."}`, plus a header of your choice, such as `Authorization`.

Passwords and keys are stored in the database and never sent to a browser.

| Once set up | What it does |
|---|---|
| Invites and recovery links | Send them from a person's **Security** tab. Recovery links only go to verified addresses. |
| Forgot password? | Appears on the sign-in page. Links last 30 minutes, and two-factor authentication still applies. |
| Email sign-in links | Off by default. Links work once and last 10 minutes, and two-factor authentication still applies. |
| Two-factor codes by email and text | Off by default. Less secure than an authenticator app. |

- An emailed code doesn't count as a second step after an email link or reset. People whose only second step is email need a recovery link if they forget their password. The same goes for texts.
- Someone who becomes an admin or manager has to verify their addresses again.
- If you turn off codes, or remove the email or text settings, people who rely on them sign in with just a password.

## Customizing the launcher

![On a phone: the launcher, a weather forecast and upcoming astronomy events](docs/phone.webp)

- **Move:** drag an app, folder or widget anywhere on the grid. On a phone, touch and hold first. With a keyboard, use Shift and the arrow keys. Each screen size keeps its own arrangement.
- **Folders:** drop one app onto another.
- **Add links and widgets:** right-click the background, or touch and hold it on a phone. Links you add are only visible to you.
- **Tidy up:** right-click the background to close the gaps.
- **Clock:** click it to change its style, or hide it. To show it again, go to **Account > Appearance**.
- **Widgets:** click one to open a larger view, or right-click it to edit or remove it. Nearly all come in two sizes and any color:

  | Widget | Styles |
  | --- | --- |
  | Clock | Analog, numerals, digital, flip, dots, rings, shapes, 24 hours, words, world |
  | Weather | Forecast, simple, hourly, rain, sun, wind |
  | Calendar | Today, month, serif, week, year |
  | Status (admins and app managers) | Overview, list, response time |
  | Countdown | Number, sphere, dots, track |
  | Progress | Bars, ring, dots |
  | Note | Note, serif, checklist |
  | Tracker | Bars, rings, history |
  | Timer | Bars, ring |
  | Astronomy | Moon, phases, planets, events |

The theme, wallpaper and app style are in **Account > Appearance**. Time format, units, search and opening apps in a new tab are in **Account > Preferences**. Search opens with ⌘K or Ctrl K, and can filter apps by category.

### App widgets

Apps can show their own values on the launcher, such as Proxmox CPU use or Sonarr's queue. Go to **Admin > Apps**, open the app, and choose **Widgets** to connect it.

| Works with | |
| --- | --- |
| Servers | Proxmox VE, Portainer, Glances, Netdata, Traefik, Grafana, Speedtest Tracker |
| Media | Jellyfin, Emby, Plex, Tautulli, Audiobookshelf, Immich, RomM |
| Downloads | Sonarr, Radarr, Lidarr, Prowlarr, Bazarr, Seerr (Overseerr, Jellyseerr), qBittorrent, SABnzbd |
| Home and files | Home Assistant, Frigate, Nextcloud, Paperless-ngx, Mealie, Karakeep, Miniflux |
| Network and code | AdGuard Home, Pi-hole 6, Gitea, Forgejo |
| Anything else | Choose **Any app with a JSON API** |

**Your own values:** choose **Add value**, enter an API path such as `/api/stats`, and pick a value from the answer. A list of numbers becomes a graph.

- **Proxmox VE** needs an API token with the `PVEAuditor` role on `/`, as `user@realm!name=secret`.
- The server reads the values, so it has to be able to reach the app's address.
- Use a read-only key. App managers can read any address of a connected app with it.
- Only people who can open an app can see its values. Values about other people, such as what's playing or who's home, are only for app managers.

### Weather

Weather comes from [Open-Meteo](https://open-meteo.com), which is free for non-commercial use and needs no key. The server contacts it, not the browser, and sends only the city you search for and coordinates rounded to about 1 km. **Current location** needs HTTPS.

## Single sign-on

In **Admin > Apps**, open an app, choose **Single sign-on** and pick a type:

| Type | For |
|---|---|
| OpenID Connect | Apps that support it, also called OIDC or OAuth. Choose this if an app has both. |
| SAML | Apps that only support SAML 2.0 |
| Reverse proxy | Apps that support neither |

### OpenID Connect

**Proxmox VE:** use the Proxmox icon and ShakerAuth generates the commands for you. Before you run them:

- Every node must be able to open `SHAKER_URL` and trust its certificate. Check with `curl https://auth.example.com/.well-known/openid-configuration`.
- List every address you open Proxmox at, including the port. Proxmox returns to the exact address in your browser.
- Keep your `root@pam` password. You'll need it to sign in if ShakerAuth is down.
- Proxmox creates each person's account the first time they sign in. New people have no permissions there until you grant some. To do that by group, create a Proxmox group named with the ShakerAuth group's key and `-shakerauth`, such as `family-shakerauth`, and give it a role.
- ShakerAuth admins get full control of the cluster unless you change the role in the last command.

**Other apps:** use `SHAKER_URL` as the issuer, the authorization code flow, and the scopes `openid profile email groups`. ShakerAuth supports S256 PKCE, signs with RS256 and has no refresh tokens.

| Claim | Value |
|---|---|
| `sub` | Permanent ID. Use this to identify people. |
| `preferred_username` | Username |
| `given_name`, `family_name`, `nickname` | First, last and display name. The last two can be missing. |
| `groups` | The key of each group they're in, plus `admins` for admins. Keys are on a group's **Settings** tab and never change. |
| `email`, `email_verified` | With the `email` scope |
| `phone_number`, `phone_number_verified` | With the `phone` scope |

Email addresses and phone numbers are sent only if their owner verified them or an admin entered them. The `_verified` claims are true only if the owner did. If your app ignores `email_verified`, don't let it match accounts by email.

### SAML

Import ShakerAuth's metadata into the app, and the app's metadata into ShakerAuth, or copy the values individually. **Name ID** is how the app identifies people: username, email or a permanent ID. Someone without an email address can't open an app that uses email.

Responses and assertions are signed with RSA-SHA256. The attributes are `username`, `email`, `name`, `given_name`, `family_name`, `nickname` and `groups`. The certificate lasts 20 years.

Sign-in has to start at the app. Encrypted assertions and single logout aren't supported.

### Apps without single sign-on

Your reverse proxy checks every request with ShakerAuth, and only lets through people who have access. Choose **Reverse proxy** and copy the configuration for nginx, Caddy or Traefik. Each app needs its own name, such as `paperless.example.com`, not just a different port.

- **Make sure the app can only be reached through the proxy.** Anyone who can open it directly skips the sign-in.
- The app gets `Remote-User`, `Remote-Name`, `Remote-Email` and `Remote-Groups` headers, which some apps can use to sign people in.
- Signing out of ShakerAuth, or losing access, takes effect at the next request.
- Phone apps and scripts can't go through a sign-in page. In nginx, copy the whole `location /` block for the paths they use, if the app protects those itself, and add `auth_request off;`. **Keep its `Remote-` lines.** Without them, anyone could impersonate another person.
- [App widgets](#app-widgets) for a protected app need its address on your network, not the one behind the proxy.

### Signing out of apps

Signing out of ShakerAuth or losing access doesn't end sessions already open inside an app, except for apps protected by your reverse proxy.

## Command line

These work whether or not the server is running, including when every admin is locked out.

| Command | What it does |
|---|---|
| `shakerauth user list` | Show everyone and how they sign in |
| `shakerauth user add <username> [first name] [last name] [--role <role>]` | Add someone and print their invite link |
| `shakerauth user link <username>` | Print a one-time link for someone who is locked out |
| `shakerauth user password <username>` | Set a new password |
| `shakerauth user code-off <username>` | Remove two-factor authentication for them, including codes by email and text and backup codes |
| `shakerauth user role <username> <role>` | Change their role: `admin`, `apps`, `people` or `member` |
| `shakerauth user enable\|disable <username>` | Enable or disable an account |
| `shakerauth user signout <username>` | End all of their sessions |
| `shakerauth user delete <username>` | Delete an account for good |
| `shakerauth group list` | Show the groups |
| `shakerauth group add <name>` | Add a group |
| `shakerauth group members <key>` | Show who is in a group |
| `shakerauth group join\|leave <key> <username>` | Add someone to a group, or remove them |
| `shakerauth backup <file>` | Copy the database |
| `shakerauth update` | Install the newest version. Run it as root, not with `shakerauth-admin`. Not for Docker. |

How to run them:

- **LXC:** `shakerauth-admin user list`. This helper uses the service's own settings and user.
- **Docker:** `docker compose exec shakerauth /shakerauth user list`
- **From this folder:** `./shakerauth user list`

## Backups

    shakerauth-admin backup /var/lib/shakerauth/backup.db                # LXC
    docker compose exec shakerauth /shakerauth backup /data/backup.db    # Docker

Uploaded wallpapers are in the `wallpapers` folder beside the database. Keep backups private: the database contains passwords, secrets and signing keys.

## Sign-in limits

| | Limit |
|---|---|
| Passwords, per account | 10 attempts every 5 minutes from one IP address, and 100 from all addresses |
| Two-factor and backup codes, per account | 10 attempts every 5 minutes, and 20 incorrect codes a day |
| All sign-in attempts, per IP address | 30 every 5 minutes |
| Reset and sign-in links, per account | 5 requests every 15 minutes |

An IPv6 /64 network counts as one address. Passkeys still work when an account reaches its limit. Behind a reverse proxy, set `SHAKER_TRUSTED_PROXIES`, or everyone shares one limit.

## Sessions

Sessions expire after 7 days without use, or after 30 days. Changes to sign-in methods, contact details, people, groups and access need a sign-in from the last 15 minutes.

Signing out clears the username, wallpaper, theme and layout from the browser. **Remember last username** in **Admin > Settings** keeps the username. After a session expires, the browser still shows the username, theme and built-in wallpaper for 30 days.

## Upgrades

Run `shakerauth update` in a container made by the installer, or [rebuild with Docker](#install-with-docker). If the database needs changes, a copy is saved first in the `backups` folder beside it.

To go back to an older version, stop ShakerAuth, delete `shakerauth.db-wal` and `shakerauth.db-shm`, replace `shakerauth.db` with the copy from `backups`, and install the older version. Anything changed since the upgrade is lost.

The version is in **Admin > Settings**, or run `shakerauth version`.

## Development

    make test       # server tests
    make check      # also checks types and formatting (needs Node)
    make package    # dist/shakerauth.tgz, for a server
    make licenses   # after changing the Go libraries

**To publish a release,** push a version tag. GitHub Actions builds the files.

    git tag v0.1.0
    git push origin v0.1.0

| Folder | Contents |
|---|---|
| `main.go`, `people.go`, `update.go` | Commands |
| `internal/server` | Web server, sign-in and single sign-on |
| `internal/store` | SQLite database |
| `web/src` | The pages and styles, in TypeScript and CSS with no framework |
| `web/art` | Programs that generated some of the images. Building doesn't need them. |
| `web/static` | The bundled pages, icons, fonts and wallpapers, all built into the program |
| `deploy` | systemd and OpenRC services, and the install scripts |

Building needs only Go.

## Credits

- **Fonts:** [Allo](https://www.npmjs.com/package/allo-font) by Josh Puckett and [Newsreader](https://github.com/productiontype/Newsreader) by Production Type (SIL Open Font License)
- **Icons:** [Lucide](https://lucide.dev) (ISC). App logos from [Dashboard Icons](https://github.com/homarr-labs/dashboard-icons) are downloaded when used and belong to their owners.
- **Wallpapers:** the Cleveland Museum of Art, the Art Institute of Chicago, The Metropolitan Museum of Art and NASA ([full list](web/static/wallpapers/CREDITS.md))
- **Astronomy:** planet maps by [Solar System Scope](https://www.solarsystemscope.com/textures/) (CC BY 4.0), and pictures and data from NASA and JPL ([NASA sources](web/static/licenses/nasa.txt), [planet sources](web/static/licenses/planets.txt))
- **Place names:** [GeoNames](https://www.geonames.org) (CC BY 4.0)
- **Go libraries:** [go.txt](web/static/licenses/go.txt)

## License

[AGPL-3.0](LICENSE). Third-party fonts, icons, images, data and libraries keep [their own licenses](web/static/licenses).
