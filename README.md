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

**Contents:** [Try it](#try-it) · [Proxmox LXC](#install-in-a-proxmox-lxc) · [Docker](#install-with-docker) · [Settings](#settings) · [Reverse proxy](#reverse-proxy) · [People and app access](#people-and-app-access) · [Google and GitHub sign-in](#google-and-github-sign-in) · [Email and text messages](#email-and-text-messages) · [Customizing the launcher](#customizing-the-launcher) · [Single sign-on](#single-sign-on) · [Command line](#command-line) · [Backups](#backups) · [Sign-in limits](#sign-in-limits) · [Signing out](#signing-out) · [Upgrades](#upgrades) · [Development](#development)

## Try it

You need [Go](https://go.dev/dl/) 1.26 or newer.

    make run

Open http://localhost:8080 and enter the setup code printed in the terminal.

## Before you install

Pick the address people will use, such as `https://auth.example.com`, and point its DNS at your reverse proxy. Passkeys are tied to this name, so choose one you'll keep.

## Install in a Proxmox LXC

In the Proxmox host's shell:

    bash -c "$(curl -fsSL https://raw.githubusercontent.com/ScripteJunkie/shakerauth/main/deploy/proxmox.sh)"

It asks for your address and a few settings, and asks again if an answer isn't valid. Then it creates a Debian 13 container with ShakerAuth in it, and prints the setup code. After that, set up your [reverse proxy](#reverse-proxy).

**To upgrade,** run `shakerauth update` in the container. Your settings and data stay as they are.

To install your own build instead, run `make package` and copy `dist/shakerauth.tgz` and `deploy/proxmox.sh` to the host. Then run `bash proxmox.sh shakerauth.tgz`.

| | |
|---|---|
| Settings | `/etc/shakerauth.env` |
| Data | `/var/lib/shakerauth` |
| Logs | `journalctl -u shakerauth`, or `/var/log/shakerauth.log` on Alpine |
| Commands | `shakerauth-admin` |

### Manual installation

These steps also work on any Linux machine with systemd, and on Alpine. If you already have a machine or container, skip step 1.

**1. Create the container.** In the Proxmox host's shell, with a free container ID and your own storage names:

    pveam update
    pveam available --section system | grep debian-13      # shows the exact template name
    pveam download local <template>
    pct create 120 local:vztmpl/<template> \
      --hostname shakerauth --unprivileged 1 --features nesting=1 \
      --cores 1 --memory 512 --rootfs local-lvm:4 \
      --net0 name=eth0,bridge=vmbr0,ip=dhcp --onboot 1 --start 1

Give it a fixed IP address, either in `--net0` or on your router, so your reverse proxy can always find it.

**2. Get ShakerAuth.** Download `shakerauth-linux-amd64.tgz` or `shakerauth-linux-arm64.tgz` from [Releases](https://github.com/ScripteJunkie/shakerauth/releases), and save it as `dist/shakerauth.tgz`. Or build that file yourself, in this folder:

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

Run only one instance at a time. You can move it between nodes, but two instances must never share a data folder. Don't store the data on NFS or SMB.

## Settings

| Variable | Default | What it does |
|---|---|---|
| `SHAKER_URL` | `http://localhost:8080` | The address people use. It must be HTTPS with a name, not an IP address, unless it's localhost. Passkeys are tied to this name, so changing it means making new ones. |
| `SHAKER_LISTEN` | `:8080` | Where the server listens |
| `SHAKER_DATA` | `./data` | Folder for the database and wallpapers |
| `SHAKER_TRUSTED_PROXIES` | none | Your reverse proxy's IP addresses or ranges, separated by commas |

## Reverse proxy

Any proxy works. It needs to:

- serve your `SHAKER_URL` name over HTTPS and pass everything to port 8080
- set `X-Forwarded-For`, so Activity shows real visitor addresses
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

**Apps are private until you assign them.** Assign an app to a group or directly to a person, from its **Access** tab. New apps start out assigned to Admins only. Anyone else won't see the app and can't use single sign-on to it. This doesn't block an app's own login page, or anyone who can reach its address directly, unless you [protect the app](#apps-without-single-sign-on).

**Groups** let you assign apps to several people at once. For example, everyone in a "Family" group gets the apps assigned to it. Two groups are built in, and their members are managed automatically: **Everyone** and **Admins**.

**Add someone** in **Admin > People**. Pick their groups, then send them the invite link. They choose their own password.

**Roles** decide who can manage ShakerAuth:

| Role | Can manage |
|---|---|
| Admin | Everything |
| App manager | Apps, single sign-on and app assignments |
| People manager | Groups, and people who are Members. Adding someone to a group gives them its apps. |
| Member | Only their own account |

Giving a member a role signs them out. If a people manager had set up their account or made them a link, it also removes their password, passkeys and connected accounts, and you get a new invite link for them. This stops the people manager from keeping access to the account.

**Accounts inside your apps:** ShakerAuth doesn't create these itself. Many apps that use single sign-on, including Proxmox, create an account the first time someone signs in. Removing someone from ShakerAuth doesn't delete those accounts.

### App icons

A new app gets the logo that matches its name, or its site's own icon if there isn't one. **Use site icon** gets the site's icon for any app, and you can also choose one or upload an image.

ShakerAuth fetches a site's icon once and keeps a copy, so browsers never ask the site for it. To update it, select **Use site icon** again. The server has to be able to reach the app's address.

Logos aren't part of ShakerAuth. The server downloads each one from [Dashboard Icons](https://github.com/homarr-labs/dashboard-icons) on GitHub the first time it's needed, and keeps a copy in the `logos` folder beside the database. Without internet access, an app shows its first letter until you upload an image or use the site's icon.

### Two-factor authentication and backup codes

People turn on two-factor authentication in **Account > Security**. Setting up an authenticator app also creates 10 backup codes, shown once. Each works once, in place of any second step, through **Use a backup code**. **Create new codes** replaces them all. If you set up two-factor authentication before backup codes existed, choose **Create codes** there.

Turning off two-factor authentication deletes the codes, even when an admin does it. A recovery link doesn't change them.

## Google and GitHub sign-in

Google and GitHub sign-in are off until you set them up in **Admin > Settings**. The setup window shows the exact callback URL to copy. It's `SHAKER_URL` followed by `/signin/google` or `/signin/github`.

**Google**

1. In the [Google Cloud console](https://console.cloud.google.com/auth/clients), create or choose a project, and fill in the consent screen if asked. Only the `openid` and `email` scopes are used.
2. Create an OAuth client of the type **Web application** and add the callback URL under **Authorized redirect URIs**. Google needs `https://` and a public domain ending, such as `.com`, except for `localhost`. The address doesn't have to be reachable from the internet.
3. Copy the client ID and secret into **Admin > Settings > Google**. If the consent screen's publishing status is **Testing**, only the test users you list can sign in.

**GitHub**

1. In [GitHub developer settings](https://github.com/settings/developers), create an **OAuth app** with `SHAKER_URL` as the homepage and the callback URL as the **Authorization callback URL**.
2. Generate a client secret, and copy it with the client ID into **Admin > Settings > GitHub**.

Each person then connects their own account in **Account > Security**. Note that:

- An account is never created or matched by email address. A Google or GitHub account that isn't connected can't sign in.
- Everyone keeps a password or a passkey as well, so nobody is locked out if you remove Google or GitHub.
- Two-factor authentication still applies. Someone who has only a passkey, and is required to have two-factor authentication, has to use the passkey.
- ShakerAuth needs to reach `oauth2.googleapis.com`, or `github.com` and `api.github.com`.

## Email and text messages

Email and text messages are optional. Without them, you copy invite and recovery links and send them yourself.

People can add a display name, email and phone number in **Account > Profile**, and people managers can fill them in. An address isn't used for sign-in, password resets or codes until its owner verifies it, by entering a code sent there or by opening an invite sent there. When a verified address is changed, the old address gets a notice.

Set these up in **Admin > Settings**, then choose **Send test**:

- **Email:** your provider's SMTP server, port, username and password. **Automatic** encryption uses TLS on port 465 and STARTTLS on any other, and never sends without it. Choose **None** only for a mail server on a network you trust.
- **Text messages:** a [Twilio](https://www.twilio.com) account, or a webhook. The webhook gets a POST request with `{"to": "+15550101234", "message": "..."}`, plus a header of your choice, such as `Authorization`.

Passwords and keys are stored in the database and never sent to a browser.

| Once set up | What it does |
|---|---|
| Invites and recovery links | **Email link** and **Text link** appear next to **Create link** on a person's **Security** tab. The person who sends it doesn't see the link. Recovery links only go to verified addresses. |
| Forgot password? | Appears on the sign-in page. The link lasts 30 minutes, and using it signs the person out everywhere else. It doesn't replace their second step. |
| Email sign-in links | Off by default. Sign in with an emailed link instead of a password. The link works once and lasts 10 minutes. A second step still applies. |
| Two-factor codes by email and text | Off by default. Lets each person choose them in **Account > Security**. Less secure than an authenticator app. |

Notes:

- A code by email doesn't count as a second step after an email link or reset, because both need only the mailbox. People whose only second step is email codes need a recovery link if they forget their password. The same goes for texts.
- Someone who becomes an admin or manager has to verify their addresses again.
- If you disable codes, or remove the email or text settings, people who rely on them sign in with just a password. If two-factor authentication is required for them, they set up an authenticator app first.
- If email stops working, use the [command line](#command-line).

## Customizing the launcher

![On a phone: the launcher, a weather forecast and upcoming astronomy events](docs/phone.webp)

Each person has their own layout:

- **Move:** drag an app, folder or widget to any place on the grid. An outline shows where it will land. On a phone, touch and hold it first. With a keyboard, use Shift and the arrow keys.
- **Screen sizes:** phones always show icons. Cards and icons are arranged separately, and so is each number of columns. Moving things on a phone doesn't change your desktop.
- **Tidy up:** right-click the background and choose **Tidy up** to close the gaps.
- **Folders:** drop one app onto another. Drag an app out of an open folder to remove it.
- **Clock:** click it to change its style, font, size, color and date, or to hide it. **Match wallpaper** picks a color based on the wallpaper, and is also available for widgets. To show a hidden clock again, go to **Account > Appearance**.
- **Your own links:** right-click the launcher and choose **Add link**. Only you can see them, and they can be moved and put in folders like any app. They have no single sign-on or status. Their site icon is only fetched from public addresses, unless you manage apps.
- **Widgets:** right-click the launcher and choose **Add widget**. On a phone, touch and hold an empty part. Click a widget to open a larger view, where you can write notes, manage a checklist, correct a tracker's history or see the full forecast. Right-click it to edit or remove it. Changes in an editor are saved as you make them, and **Cancel** undoes them. Most have several styles, and nearly all come in two sizes and any color:

  | Widget | Styles |
  | --- | --- |
  | Clock | Analog, numerals, digital, flip, dots, rings, shapes, 24 hours, words, world |
  | Weather | Forecast, simple, hourly, rain, sun, wind |
  | Calendar | Today, month, serif, week, year |
  | Status | Overview, list, response time |
  | Countdown | Number, sphere, dots, track |
  | Progress | Bars, ring, dots |
  | Note | Note, serif, checklist |
  | Tracker | Bars, rings, history |
  | Timer | Bars, ring |
  | Astronomy | Moon, phases, planets, events |
  | Pet | Cat |

  The 24 hours clock shows the real sunrise and sunset if you also have a weather widget for its time zone.

  On the widget itself, use the plus button to add one to a tracker, the play button to start or pause a timer, and the boxes to check off a list. Clicking an app's widget opens the app, and **Details** in its right-click menu shows everything the app reports.

Newly assigned apps appear at the end.

**Account > Appearance** has the theme, the wallpaper, the clock, how apps are shown and whether icons have names. **Account > Preferences** has the time format, the temperature unit, whether the home page shows search and whether apps open in a new tab. With search hidden, ⌘K, Ctrl K and the account menu still open it. Wallpapers include paintings, space images, animated patterns, gradients, shapes and your own image. Animated ones pause in a hidden tab, and show a still image if your device asks for reduced motion or has no graphics acceleration.

To filter apps by category, open search and choose a category or type its name.

### App widgets

Apps can show their own values on the launcher, such as Proxmox CPU use, Sonarr's queue or who is streaming. Each value can be its own widget. Go to **Admin > Apps**, open the app, and choose **Widgets** to connect it. The page says which key each app needs.

| Works with | |
| --- | --- |
| Servers | Proxmox VE, Portainer, Glances, Netdata, Traefik, Grafana, Speedtest Tracker |
| Media | Jellyfin, Emby, Plex, Tautulli, Audiobookshelf, Immich, RomM |
| Downloads | Sonarr, Radarr, Lidarr, Prowlarr, Bazarr, Seerr (Overseerr, Jellyseerr), qBittorrent, SABnzbd |
| Home and files | Home Assistant, Frigate, Nextcloud, Paperless-ngx, Mealie, Karakeep, Miniflux |
| Network and code | AdGuard Home, Pi-hole 6, Gitea, Forgejo |
| Anything else | Choose **Any app with a JSON API** |

**Your own values:** choose **Add value**, enter an API path such as `/api/stats`, and pick a value from the answer. A list of numbers becomes a graph. This also works for the apps above, for values that aren't built in.

- **Proxmox VE** needs an API token with the `PVEAuditor` role on `/`, as `user@realm!name=secret`.
- Your server reads the values, so it has to be able to reach the app's address.
- Credentials are stored in the database and never sent to a browser. App managers can read any address of a connected app with them, so give each app a key that can only read.
- Everyone who can open an app can see its values, including those you add yourself. Built-in values about other people, such as what's playing or who's home, are only for app managers.

The status widget checks each app's address from the server, at most once a minute and only while someone has the widget open.

### Weather

The weather widget uses [Open-Meteo](https://open-meteo.com), which is free for non-commercial use and needs no key. Your server contacts it, not the browser. It sends only the city you search for and coordinates rounded to about 1 km. **Current location** needs HTTPS and asks for permission first, and only if someone uses the weather widget. The name of your current location comes from a list of towns built into ShakerAuth, so finding it doesn't send a request.

### Astronomy

The Moon, planets and events are calculated in the browser. Set a location to see which events are visible from there. Without one, the widget uses your weather widget's if it's in the same time zone.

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

**Your own software:** any OpenID Connect library works. Give it `SHAKER_URL` as the issuer, use the authorization code flow, and ask for `openid profile email groups`. ShakerAuth supports S256 PKCE, signs with RS256 and has no refresh tokens. Identify people by `sub`, which never changes. `preferred_username` is their username, `given_name` and `family_name` are their first and last name (some people have no last name), `nickname` is their display name if they have one, and `groups` lists the key of each group they're in, plus `admins` for admins. A group's key is on its **Settings** tab and never changes.

The `email` scope gives `email` and `email_verified`, and `phone` gives `phone_number` and `phone_number_verified`. An address is sent only if its owner verified it or an admin entered it. `email_verified` and `phone_number_verified` are true only if the owner verified it. If your app ignores `email_verified`, don't let it match accounts by email.

### SAML

Import ShakerAuth's metadata into the app, and the app's metadata into ShakerAuth. If the app can't import a file, copy the values individually. **Name ID** is how the app identifies people: their username, their email, or an ID that never changes. Someone without an email address can't open an app that uses email.

Responses and assertions are both signed with RSA-SHA256. The attributes are `username`, `email`, `name`, `given_name`, `family_name`, `nickname` and `groups`, with the same values as OpenID Connect. The certificate lasts 20 years.

Sign-in has to start at the app, which is what happens when someone opens it from the launcher. Encrypted assertions and single logout aren't supported.

### Apps without single sign-on

Your reverse proxy checks every request with ShakerAuth, and only lets through people who have access to the app. Choose **Reverse proxy** and copy the configuration for nginx, Caddy or Traefik. Each app needs its own name, such as `paperless.example.com`. A different port on the same name isn't enough, because browsers share cookies between ports.

- **Make sure the app can only be reached through the proxy.** Anyone who can open it directly skips the sign-in.
- The app gets `Remote-User`, `Remote-Name`, `Remote-Email` and `Remote-Groups` headers. Some apps can use them to sign the person in. The proxy replaces any that a visitor sends.
- Signing out of ShakerAuth, or losing access, takes effect at the next request.
- Phone apps and scripts can't go through a sign-in page. In nginx, copy the whole `location /` block for the paths they use, if the app protects those itself, and add `auth_request off;`. **Keep its `Remote-` lines.** Without them, anyone could impersonate another person.
- [App widgets](#app-widgets) for a protected app need its address on your network, not the one behind the proxy. The status widget only shows whether the proxy answers.

### Signing out of apps

Except for apps protected by your reverse proxy, signing out of ShakerAuth or losing access to an app doesn't end sessions already open inside that app.

## Command line

These commands work whether or not the server is running. Use them to regain access if every admin is locked out.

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

Uploaded wallpapers are in the `wallpapers` folder beside the database. Keep backups private: the database holds the secrets behind authenticator codes, the key that signs people in to apps, your email and text message passwords, and your Google and GitHub client secrets.

## Sign-in limits

| | Limit |
|---|---|
| Passwords, per account | 10 attempts every 5 minutes from one IP address, and 100 from all addresses |
| Two-factor and backup codes, per account | 10 attempts every 5 minutes, and 20 incorrect codes a day |
| All sign-in attempts, per IP address | 30 every 5 minutes |
| Reset and sign-in links, per account | 5 requests every 15 minutes |

An IPv6 /64 network counts as one address. Passkeys still work when an account reaches its limit.

Set `SHAKER_TRUSTED_PROXIES` if you use a reverse proxy, or everyone will share the proxy's limit.

## Signing out

Signing out clears everything personal from the browser and from any other ShakerAuth tabs: the username, wallpaper, theme and layout. An uploaded wallpaper is never kept in the browser's cache. The same happens if you're signed out from another device or by an admin, or if your account is disabled.

If **Remember last username** is on in **Admin > Settings**, only the username is kept, in a cookie for the sign-in page. It changes when someone else signs in, and turning the setting off clears it.

Sessions expire after 7 days without use, or after 30 days. For the next 30 days, that browser still shows the username, theme and built-in wallpaper, so only the password is needed. **Use another account** clears them. An uploaded wallpaper isn't shown until the person signs in.

If a page is open when the session expires, it's hidden until the same person signs in again. Anything they had typed is still there. Changes to sign-in methods, contact details, people, groups and access need a sign-in from the last 15 minutes, and ask for one on the same page.

## Upgrades

Run `shakerauth update` in a container made by the installer, or [rebuild with Docker](#install-with-docker). If the database needs changes, ShakerAuth makes them when it starts, and first saves a copy in the `backups` folder beside the database. If a change fails, the database stays as it was.

An older version won't open a database from a newer one. To go back, stop ShakerAuth, delete `shakerauth.db-wal` and `shakerauth.db-shm`, replace `shakerauth.db` with the copy from `backups`, and install the older version. Anything changed since the upgrade is lost.

The version is in **Admin > Settings**, or run `shakerauth version`.

## Development

    make test       # server tests
    make check      # also checks types and formatting (needs Node)
    make package    # dist/shakerauth.tgz, for a server
    make licenses   # after changing the Go libraries

**To publish a release,** tag it and push the tag. GitHub Actions runs the checks and builds the files that the installer and `shakerauth update` download.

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

The scripts and styles are bundled by esbuild through Go, so building needs only Go.

## Credits

[Allo](https://www.npmjs.com/package/allo-font) by Josh Puckett and [Newsreader](https://github.com/productiontype/Newsreader) by Production Type (both SIL Open Font License), [Lucide](https://lucide.dev) icons (ISC), and app logos from [Dashboard Icons](https://github.com/homarr-labs/dashboard-icons), which belong to their owners. The paintings are from the Cleveland Museum of Art, the Art Institute of Chicago and The Metropolitan Museum of Art, and the space pictures are from NASA. [CREDITS.md](web/static/wallpapers/CREDITS.md) lists them all. Place names are from [GeoNames](https://www.geonames.org) (CC BY 4.0). The planets are drawn from maps by [Solar System Scope](https://www.solarsystemscope.com/textures/) (CC BY 4.0). The moon, most pictures of events in the sky, and eclipse dates are from NASA, and planet positions use JPL's published elements. Each picture's source is in [nasa.txt](web/static/licenses/nasa.txt) and [planets.txt](web/static/licenses/planets.txt).

## License

ShakerAuth is licensed under the [GNU Affero General Public License, version 3](LICENSE). If you change it and let other people use it, including over a network, you have to offer them your source code.

These have their own terms and aren't covered by that license:

- **App logos** aren't included. They're downloaded when you use them, belong to their owners, and are only there to identify each app.
- **Maps, fonts, Lucide icons and place names** keep the licenses listed under Credits and in [`web/static/licenses`](web/static/licenses).
- **Paintings and NASA pictures** are in the public domain.
- **Go libraries** built into the program are listed with their licenses in [go.txt](web/static/licenses/go.txt).
