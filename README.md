# Hoppa

Remote support for a corporate network:
a central server routes every connection, keeps a shared address book in
MariaDB, and technicians sign in with SAML 2.0 single sign-on. A lightweight
agent runs on each Windows workstation and shows a device ID and a 4-digit PIN;
a technician who enters both in the web console gets the screen, keyboard and
mouse in a browser tab. Technicians install nothing.

This repository is the **server and web console**. The Windows agent and
the Hoppa app (the user's program with ID and PIN) are a separate project,
`hoppa-agent`, built and released on their own (MSI for
Intune); see its README.

```
 Technician browser                 Debian host (Docker)                          Workstation
┌──────────────────┐  HTTPS/WSS  ┌───────────────────────────────────────┐  WSS   ┌──────────────────────┐
│ Next.js console  │────────────►│ caddy (TLS, routing)                  │◄───────│ HoppaAgent svc       │
│ viewer (canvas)  │             │   ├─ /api/core /ws /saml ────────► server (Go)  │ (SYSTEM)             │
└──────────────────┘             │   └─ everything else ──────────► web (Next.js)  │  ├─ Hoppa app        │
        │ SAML                   │ server: rendezvous, relay, API, SAML SP         │  └─ worker per       │
        ▼                        └──────────────────┬────────────────────┘        │     session (SYSTEM  │
   IdP (Entra ID / ADFS)                            │ SQL                         │     in user session) │
                                                    ▼                             └──────────────────────┘
                                 Existing MariaDB server: devices, groups, users, audit log
```
Connection flow: the agent keeps a WebSocket control channel to the server. When
a technician enters ID + PIN, the server forwards the request; the agent checks
the PIN, starts a worker in the console session, and both the worker and the
browser join a relay slot on the server, which forwards frames and input between
them. Every attempt is written to the audit log; the PIN changes after each session.

## Repository layout

| Folder | Contents |
|---|---|
| `libs/proto` | Wire protocol; the agent project has a copy that must stay compatible (`proto_test.go` is identical in both) |
| `server/` | Rendezvous, relay, REST API, SAML, MariaDB schema |
| `web/` | Next.js 16 + Material UI console and viewer (corporate colours in `web/src/app/theme.ts`) |

## Deploying the server (Debian + Docker)

MariaDB is not part of the stack; use your existing server (10.6 or newer).
Create the database and an account for Hoppa; the server creates its
tables on first start:

```sql
CREATE DATABASE hoppa CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
CREATE USER 'hoppa'@'%' IDENTIFIED BY '<password>';   -- or restrict '%' to the Docker host
GRANT ALL ON hoppa.* TO 'hoppa'@'%';
```

```sh
git clone <this repo> hoppa && cd hoppa
cp .env.example .env        # hostname, database, secrets
mkdir -p certs config        # corporate TLS cert/key go in ./certs
docker compose up -d --build
```

- Point a DNS record (e.g. `admin.exempelkommun.se`) at the host and set `HOPPA_SITE_ADDRESS`
  and `PUBLIC_URL` to it.
- TLS: put the certificate and key from your internal CA in `./certs` and set
  `HOPPA_TLS=/certs/server.crt /certs/server.key`. `HOPPA_TLS=internal` uses Caddy's
  own CA, which is fine for a first test. Agents then need `--insecure`, or
  `--ca-file` pointing at Caddy's root certificate (it is in the `caddy-data` volume).
- First start: open the console and sign in with **admin / admin**. You are
  asked to create the first administrator; the setup account is then deleted.
  Configure the sign-in methods under **Administration → Sign-in**.
- Health: `curl -k https://admin.exempelkommun.se/healthz`.
- Database: set `DB_HOST` in `.env`. For a MariaDB running on the Docker host
  itself use `host.docker.internal`; the account must then be allowed to
  connect from the Docker network, not only from `localhost`.
- Backups: all data is in the `hoppa` database (include it in your normal
  MariaDB backups); the `server-data` volume holds the SAML signing certificate
  (keep it, or re-upload the SP metadata to the IdP).

## Separate ports for agents and management

By default everything shares port 443. To open the management console only to
IT networks while agents reach the server from every client network, run the
console on 8443 instead:

| Port | Answers | Open to |
|---|---|---|
| 443 | Agents only: `/api/agent/*`, `/ws/agent`, `/ws/agent/session`, `/healthz`. Everything else returns 404. | All client networks |
| 8443 | Console, sign-in (Entra, SAML), technician API and the remote viewer (`/ws/viewer`). The agent paths return 404 here. | IT / technician networks |

1. In `.env`: `PUBLIC_URL=https://admin.exempelkommun.se:8443`. `NEXTAUTH_URL`
   follows it automatically. Keep `HOPPA_SITE_ADDRESS` as it is.
2. Start with `docker compose -f docker-compose.yml -f docker-compose.split.yml up -d --build`
   (add `-f docker-compose.cluster.yml` when running several servers).
3. OpenID Connect / Entra ID: change each provider's redirect URI to
   `https://admin.exempelkommun.se:8443/api/auth/callback/<provider-id>`
   (Administration → Sign-in shows it).
4. SAML: the reply URL (ACS) becomes `https://admin.exempelkommun.se:8443/saml/acs`.
   The default entity ID would change too. To keep the existing one in the IdP,
   set *Own entity ID* to `https://admin.exempelkommun.se/saml/metadata` under
   Administration → Sign-in and only update the reply URL there.
5. Agents need no change: their server address (`https://admin.exempelkommun.se`)
   was set at installation and still points at 443.
6. Technicians use `https://admin.exempelkommun.se:8443`; update bookmarks and links.

With a load balancer (next section), add a second virtual server on the same VIP for
port 8443, with its own pool whose members use port 8443 and the same health
check on port 8443. If a WAF profile is used, exclude `/ws/agent*` and
`/api/agent/*` on the 443 virtual server and `/ws/viewer` on the 8443 one.
The 443 virtual server's health check (`/healthz`) works unchanged.

## Several servers behind a load balancer

Two (or more) Debian servers can run the full stack (Caddy, console, server)
behind one load balancer, sharing the central MariaDB. This spreads
the load and keeps the service up if one server fails.

```
agents + technicians ──► load balancer admin.exempelkommun.se:443
                           ├─► hoppa1 (Caddy :443 → web, server)  ─────┐
                           └─► hoppa2 (Caddy :443 → web, server)  ─────┤─► MariaDB
                                 ▲ private :8080 between the servers ──┘
```

How it works: each agent keeps one permanent connection to whichever server
the load balancer picked. The servers record in the database which agent and which
remote session is on which server. If a technician's request lands on the
other server, that server forwards it over the private port 8080. No
persistence (sticky sessions) is needed on the load balancer, and agents need no
change. Running without `docker-compose.cluster.yml` is the normal
single-server mode.

### Preparing the servers

1. Install both servers as in "Deploying the server", from the same Git commit
   (the console's build ID must match on both).
2. Use the same `.env` on both except for these three lines (see `.env.example`):
   ```
   NODE_ID=hoppa1                 # hoppa2 on the other server
   NODE_URL=http://10.1.2.11:8080 # this server's private address
   NODE_BIND=10.1.2.11            # same IP; port 8080 listens only there
   ```
   Everything else must be identical, in particular `PUBLIC_URL`,
   `ENROLL_KEY` (if used), `INTERNAL_KEY` (the servers also use it to authenticate
   each other, and it encrypts the stored sign-in secrets), `NEXTAUTH_SECRET` and the certificate in
   `./certs`.
3. Start both with
   `docker compose -f docker-compose.yml -f docker-compose.cluster.yml up -d --build`.
4. SAML only: both servers must sign with the same SP key. Copy it from the
   first server to the second and restart the second:
   ```sh
   # on hoppa1
   docker compose cp server:/data/saml-sp.crt . && docker compose cp server:/data/saml-sp.key .
   # copy both files to hoppa2, then there
   docker compose cp saml-sp.crt server:/data/ && docker compose cp saml-sp.key server:/data/
   docker compose -f docker-compose.yml -f docker-compose.cluster.yml restart server
   ```
5. Check: `curl http://10.1.2.11:8080/healthz` from the other server answers.

### Load balancer configuration

Any load balancer that supports WebSocket works. The names of the settings
differ between products.

**Recommended: Layer 7 HTTPS virtual server.** The load balancer terminates TLS,
adds `X-Forwarded-For` and re-encrypts to the servers. The session log then
shows the real client addresses.

| Object | Setting |
|---|---|
| **Real servers** | `hoppa1` 10.1.2.11 and `hoppa2` 10.1.2.12 |
| **Health check** | Type HTTPS, port 443, `GET /healthz`, expected status 200, interval 5 s, timeout 3 s, 3 retries. The Host header and SNI must be the public name (`admin.exempelkommun.se`), otherwise Caddy does not recognise the site. `/healthz` checks the server and the database. Add a second check `GET /login` → 200 if the console should be checked too. |
| **Real server pool** | Both real servers on port 443, with the health check(s) above and SSL to the real server enabled (re-encrypt), since Caddy only serves HTTPS. |
| **Virtual server** | Type Layer 7, port 443, the VIP that `admin.exempelkommun.se` resolves to, profile HTTPS, method **Least Connection**, persistence **none**. |
| **Client SSL profile / certificate** | The same corporate certificate as in `./certs` on the servers, so agents trust both paths. |
| **HTTP(S) profile** | Insert `X-Forwarded-For`: on. Client and server idle timeouts: at least 120 s. Agents and the relay send a ping every 25 s, so any timeout above 30 s works. WebSocket upgrades must pass (`/ws/*`). |
| **WAF profile** (if used) | Exclude `/ws/*` and `/api/agent/*`: they carry binary screen data and agent traffic. |
| **Port 80** (optional) | A redirect to HTTPS, or none at all: nothing in Hoppa uses plain HTTP. |

Then set the load balancer's addresses that connect to the servers (its interface
or SNAT pool IPs) in `.env` on both servers and restart Caddy:

```
HOPPA_TRUSTED_PROXIES=10.1.2.5/32 10.1.2.6/32
```

Caddy then takes the client address from the rightmost `X-Forwarded-For`
entry the load balancer added. A client cannot spoof it by sending the header
itself.

**Alternative: Layer 4 TCP 443 passthrough.** This is simpler: no certificate
on the load balancer, and each server's Caddy terminates TLS. Use method Least
Connection, no persistence, and a TCP or HTTPS health check as above. With
full NAT the servers only see the load balancer's address, so the session log shows
it instead of the client's. Leave `HOPPA_TRUSTED_PROXIES` empty in that case.

### Firewall

| From | To | Port |
|---|---|---|
| Agents and technicians | Load balancer VIP | TCP 443 |
| Load balancer | both servers | TCP 443 |
| *Split ports only:* technicians (IT networks) | Load balancer VIP | TCP 8443 (and agents only on 443) |
| *Split ports only:* load balancer | both servers | TCP 8443 |
| hoppa1 ↔ hoppa2 | each other's private IP | TCP 8080 (only between the servers) |
| both servers | MariaDB | TCP 3306 |

### Operation

- **Updates:** update one server at a time. Its agents reconnect to the
  other server within seconds, and remote sessions running on it end and must
  be reconnected. Disabling the real server on the load balancer first only lets
  existing connections drain, because agent connections are permanent.
- **When a server fails:** the load balancer health check takes it out of the
  pool. Its agents reconnect to the other server. The address book stops
  showing the failed server's agents online at most 30 s after its last
  heartbeat (about 40 s after the failure). Its open sessions are marked
  "interrupted" in the session log after 2 minutes.
- **Capacity:** the screen data of a session passes through one server. If
  the technician's and the agent's connections land on different servers, it
  also crosses the private link between them once.
- **Limits:** the "5 wrong PINs" lock per technician is counted per server.
  A technician can therefore try up to 10 times in 15 minutes when the two
  servers each handle half of the attempts. The per-device lock is unaffected,
  because all connection attempts to a device are handled by the server it is
  connected to.

## Sign-in

Sign-in methods are configured in the console under **Administration →
Sign-in**; nothing about them goes in `.env`. Any combination can be enabled,
and the login page shows a form or button for each:

| Method | Notes |
|---|---|
| Local accounts | Username and password stored in the database (bcrypt). On by default. Users change their own password under *My profile*. |
| LDAP | OpenLDAP or Active Directory: service account, user filter, groups from `memberOf` and/or a group search. *Test connection* and *Test sign-in* show each step, the groups found, the roles and the Hoppa account the user would sign in to. **User sync** can create the accounts (below). |
| SAML 2.0 | Any SAML IdP (Entra ID, ADFS, Keycloak…). IdP metadata as URL or pasted XML; *Test metadata* checks it. |
| OpenID Connect | Any number of providers, each with its own button. Type *Microsoft Entra ID* reads the user's groups through Microsoft Graph; generic providers take them from a token claim. |

Secrets (LDAP service password, client secrets) are stored encrypted with a
key derived from `INTERNAL_KEY`; after changing `INTERNAL_KEY`, enter them
again. At least one method must stay enabled.

**First start.** With no administrator who can sign in, the server creates a
setup account **admin / admin**. It can do one thing: create the first local
administrator, after which it is deleted. It comes back only if no local
administrator exists and no other sign-in method is enabled.

**Accounts come first.** Nobody gets an account by signing in. An
administrator creates it under **Administration → User accounts → Add user**
(username, display name and e-mail, the last two required, and unique e-mail),
or LDAP user sync does. Each account lists the **sign-in methods** it may use:
Local, LDAP, SAML and/or OIDC. A sign-in is let in only when it matches an
enabled account that allows that method; otherwise the login page says there
is no account.

- **Local**: the username and the account's password.
- **LDAP**: the directory entry (its `entryUUID`/`objectGUID`, DN, or the
  *username attribute*; several can be listed, e.g. `uid,sAMAccountName`).
- **SAML** and **OIDC**: each has *Match accounts by*: the Hoppa attribute
  (e-mail or username) and the assertion attribute or token claim it is
  compared with. Defaults: SAML matches e-mail against the e-mail attributes
  (or the NameID for username); OIDC matches e-mail against `email`, and Entra
  ID against `preferred_username` (the UPN), since Entra only sends `email`
  with that optional claim. Only match on a claim the IdP controls.

**LDAP user sync** (Administration → Sign-in → LDAP → User sync) creates and
updates accounts from the directory every *N* minutes, or with *Sync now*:

- *Whole OUs*: every user under the listed OUs that matches the user filter;
  *Members of groups*: the direct members of the listed groups (nested groups
  are not followed).
- New accounts get the chosen sign-in methods (default LDAP). Name, e-mail and
  username of synced accounts come from the directory.
- Users whose groups are linked to a role (by name or DN) get that role.
- *When a user is no longer in the directory*: **do nothing**, **disable the
  account** (default; its sessions end) or **delete the account**, *after N
  days*. The days count from the first sync that no longer finds the user
  (0 = at that sync), so the delay is the setting plus at most one sync
  interval. A user who comes back in time is not touched; a disabled account
  is enabled again. Deleting removes the account's settings, favourites and AI
  conversations; the session log keeps its entries. The Users list shows
  "not in directory" for accounts waiting out the time.
- Accounts an administrator created are only linked and given their LDAP
  roles, never disabled or deleted. When the directory cannot be read, or
  returns nobody, no account counts as missing.
- Users without a username, name or e-mail are skipped. *Preview* shows what a
  sync would do before you switch it on. In a cluster only one server runs it.

### Microsoft Entra ID (OpenID Connect)

1. Entra admin center → App registrations → New registration. Redirect URI
   (Web): `https://admin.exempelkommun.se/api/auth/callback/<provider-id>` – the
   provider dialog shows the exact value. (Use ID `azure-ad` to keep an
   existing registration's `/api/auth/callback/azure-ad`.)
2. Certificates & secrets → new client secret.
3. API permissions → Microsoft Graph → **Application** permissions
   `User.Read.All` and `GroupMember.Read.All` → *Grant admin consent*. They
   are used to read the signed-in user's groups and for the user search
   under Administration.
4. Administration → Sign-in → *Add provider*, type Microsoft Entra ID: tenant
   ID, client ID and secret.

After the provider's login the console collects the groups and hands them to
the Go server over the internal Docker network (`/internal/login`, protected by
`INTERNAL_KEY` and not routed by Caddy). The Go server picks the role and
creates the session, so every method ends up with the same session and the
same permission checks.

### SAML 2.0

The server is the SAML service provider. Administration → Sign-in → SAML shows
the values to give the IdP (entity ID, reply URL, SP metadata URL and
certificate):

| Setting | Value |
|---|---|
| Entity ID / Identifier | `https://admin.exempelkommun.se/saml/metadata` |
| Reply URL / ACS | `https://admin.exempelkommun.se/saml/acs` |
| SP metadata | `https://admin.exempelkommun.se/saml/metadata` |
| Sign-on URL | `https://admin.exempelkommun.se/login` |

**Microsoft Entra ID:** Enterprise applications → New → Create your own →
Non-gallery → Single sign-on → SAML. Enter the values above (or upload the SP
metadata). Under Attributes & Claims add a group claim (Security groups; send
the group ID, or for cloud groups the display name). Paste the *App Federation
Metadata Url* as IdP metadata URL.

**ADFS:** Add Relying Party Trust → import from the SP metadata URL. Claim
rules: send LDAP attributes `E-Mail-Addresses` → E-Mail Address,
`Display-Name` → Name, `Token-Groups - Unqualified Names` → Group; transform
the e-mail address to Name ID. IdP metadata URL:
`https://adfs.exempelkommun.se/FederationMetadata/2007-06/FederationMetadata.xml`.

## Roles and permissions

Managed under **Administration** in the console (administrators only):

- **Roller** – each role lists the directory groups that give it (names or
  object IDs; LDAP DNs separated by `;` or new lines) and its permissions: connect, show PIN, edit display names and
  notes, see everyone's sessions, and which **client groups** it may see (or
  all clients). Administrator roles may do everything and are checked first.
  Three roles are created on first start, without groups: an administrator
  role, a technician role for all clients and one with no client groups until
  an administrator assigns some. Add your directory groups to them, or create
  your own roles.
- **User accounts** – add accounts, choose their sign-in methods and roles,
  grant extra client groups, disable or remove them. Disabling ends the user's
  sessions at once.
- **Klientgrupper** – create groups and move clients between them. Only
  administrators can change which group a client belongs to.

A user can have **several roles**; their permissions and client groups add
up, and any administrator role makes the user an administrator. Roles come
from three places: set on the account by an administrator, from LDAP groups
(sync and LDAP sign-in), and from SAML/OIDC group claims (each sign-in). The
roles from groups are recalculated every time; permission changes apply
immediately. An account without any role cannot sign in. The local
administrator from the first start is the way in while the groups are not set
up yet.
Technicians do not see, and cannot connect to, clients outside their client
groups. The **Användare** tab shows everyone with their role and whether they
are signed in, active or in a remote session right now.

## The agent

Built, installed and released from the `hoppa-agent` repository: an MSI for
Intune (`SERVER=https://admin.exempelkommun.se ENROLLKEY=<shared enrollment key>`) or
`hoppa-agent.exe install`, or a ready installer from Administration →
Clients (below). The agent needs the server's address and an enrollment key
or installer token; both are fixed at installation and cannot be changed by
the user.

### Client installers (Administration → Clients)

Instead of building `msiexec` command lines, download ready installers:

1. In the agent repository run `.\scripts\build.ps1 -Bundle` (add `-Brand` for
   your brand). It writes `dist\<agent>-release-<version>.zip`.
2. Upload that zip under **Administration → Clients → Upload release bundle**.
   It is stored in the database, so every server in a cluster can use it.
3. **New installer**: a name, the server address, the client group new devices
   go to, an optional expiry date for its enrollment token, and agent settings
   (PIN length, keep the PIN, frame rate, and which CA to trust for the server
   connection – the system store, or only a CA you paste, which stops TLS
   interception by any other certificate).
4. Download **EXE** (run it; it asks for administrator rights and installs the
   service) or **MSI** (`msiexec /i <file>.msi /qn`, no properties needed).

Each installer has its **own enrollment token**, embedded in the file. The
table shows how often it was used. *New enrollment token* or *Withdraw* stops
the old files from registering new devices; installed devices keep working.
The **shared enrollment key** (for msiexec command lines such as
`ENROLLKEY=…` and existing installations) is set on the same page: *Show*,
*Generate new key*, or type one. It replaces `ENROLL_KEY` from `.env`, which is
now optional and only used while no key is set in the console. Changing it does
not affect installed agents. Switch off *Shared enrollment key* once all
clients use installer tokens. MSIs are built with `wixl` (msitools,
included in the server's Docker image); the files are not code-signed.

### Agent certificates

With **Administration → Clients → Agent certificates** on, the server runs its
own certificate authority (ECDSA P-256, valid 10 years, key stored encrypted
with `INTERNAL_KEY`). Each agent makes its own key (kept DPAPI-encrypted on the
client), gets a device certificate (30, 90 or 365 days) and signs a challenge
every time it connects, so a copied device token or enroll key is not enough
to pose as a device. The check happens in the application, so it works behind
Caddy and a load balancer that terminate TLS.

- **Off**: device tokens only, as before.
- **On**: agents get certificates when they register, or at their next
  connection; older agents without certificate support still work. Use this
  while updating the agents.
- **Required**: only agents that prove a valid certificate may connect or
  register. The page shows how many devices would be cut off first.

Agents renew when a third of the lifetime is left, with a new key each time. A
client switched off for longer than the lifetime registers again (as a new
device). *Revoke certificate* in a device's dialog disconnects it; with
certificates required it must register again. Deleting a device deletes its
certificates.

## Development

Requirements: Go 1.26, Node 22, a MariaDB.

```sh
# server against a local MariaDB; sign in with admin / admin the first time
PUBLIC_URL=http://localhost:3000 TRUST_PROXY=true INTERNAL_KEY=dev-internal-key-0123456789abcdef0123 \
ENROLL_KEY=dev-enroll-key-0123456789 LISTEN_ADDR=127.0.0.1:8080 DATA_DIR=./.data \
DB_DSN='hoppa:pw@tcp(127.0.0.1:3306)/hoppa?parseTime=true&loc=UTC' \
go run ./server

# console; the rewrites in next.config.ts proxy core paths (and WebSockets) to the server
cd web && HOPPA_BACKEND_URL=http://127.0.0.1:8080 DB_HOST=127.0.0.1 DB_PASSWORD=pw npm run dev

# agent: build in the hoppa-agent repository, then e.g.
#   hoppa-agent.exe install --scope user --server http://localhost:3000 --enroll-key dev-enroll-key-0123456789

go test ./...            # Go tests
cd web && npm run lint   # console lint
```

### Adding features to the console

- Pages live in `web/src/app/(console)/` and get the navigation shell automatically;
  add the link in `web/src/components/AppShell.tsx`.
- Call the core API from the browser with `core.*` / `api()` in `web/src/lib/api.ts`.
- Server-side features can be written in TypeScript as route handlers under
  `web/src/app/api/`. `web/src/app/api/stats/route.ts` is the template:
  `getUser(request)` authenticates through the core server, `db()` gives a
  MariaDB pool. The schema is owned by the Go server (`server/core/db.go`),
  so add new tables there to keep both sides consistent.
- Paths `/api/core/*`, `/api/agent/*`, `/ws/*`, `/saml/*`, `/logout` and
  `/healthz` belong to the Go server (see `deploy/Caddyfile`).

## Security notes

- The 4-digit PIN is a consent mechanism (the user reads it out) more than a
  secret. The server locks a device after 5 wrong PINs in 15 minutes, and a technician account
  the same way; every attempt is logged with the technician's identity.
- Agents register with the shared `ENROLL_KEY`, then authenticate with a
  per-device token (stored hashed). Deleting a device in the console revokes
  its token; the agent re-registers with a new ID.
- Each session uses a one-time relay key; only the technician who opened the
  session can attach the viewer.
- Web sessions are random tokens stored hashed in MariaDB (HttpOnly, SameSite=Lax);
  state-changing API calls require an `X-Requested-With` header (CSRF).
- The Hoppa app shows a coloured dot and the technician's name while connected;
  the user can end the session from its window or tray menu.
- **Administration → General → Show PIN in the address book** lets
  technicians look up a device's current PIN ("Visa kod"). The agent reports its PIN to the server, which keeps
  it in memory only; every lookup is logged as "PIN-kod visad". With it enabled
  the PIN no longer proves the user agreed to the session, so keep it off unless
  you need it.

## Address book clean-up, profile and favourites

- Devices that have not been in contact for the number of days set under
  **Administration → General** (default 90; 0 keeps them forever) are removed
  automatically. The server checks at
  start and every 6 hours. Their session log entries stay and show "Borttagen
  enhet". If the agent is still installed and comes back, it registers again
  and appears with a new ID. Administrators can also remove a device at any
  time (Adressbok > Redigera > Ta bort).
- **Min profil** (user menu, top right) shows the technician's account and
  lets them choose which columns they see in Fjärrsessioner: device name,
  technician, IP address, duration and data. This only changes their own view;
  the log itself is always complete. Settings are stored per user in the
  `user_prefs` table.
- Favourites: the star in the address book, or **Min profil > Favoriter**,
  marks devices a technician often helps. "Endast favoriter" in the address
  book shows only those. Favourites are personal, and they disappear when the
  device is removed.
- Fjärrsessioner shows 50 entries per page and can be filtered on one or more
  statuses.

## AI assistant

Technicians can open an AI chat beside the remote screen (robot button in the
remote window's toolbar). It answers support questions in Swedish, with
numbered steps and copyable commands. Nothing from the remote computer
(clipboard, user name, host name) is sent automatically; the model only learns
the device's OS and agent version. Screenshots are an extra opt-in (below).

**Switching it on**

1. Under **Administration → AI assistant**: enter the provider's API key,
   add the models to offer (*Load from provider* lists them; *Test* sends a
   one-word question), pick the default and switch the assistant on. It
   applies within seconds, without a restart.
2. Under **Administration > Roller**, tick **Använda AI-assistenten** on the
   roles that may use it. Administrators always may.
3. Firewall: allow the console servers outbound to the AI service, for
   Claude `api.anthropic.com:443`. Browsers never talk to the AI service and
   never see the key.

While it is off (the default) nothing of the feature is shown, the
`/api/ai/*` routes answer 404, and no outbound calls are made.

**Screenshots (optional).** With *Allow screenshots* on, technicians whose
role has **Skicka skärmbilder av fjärrdatorn till AI-assistenten** get a
button next to the chat input. It attaches the current remote frame, scaled
to at most 1600 px wide as JPEG, to the next question, so the model can read
an error dialog.
- The technician sees the image and a warning before sending and can remove
  it.
- One image per question; the server only accepts a JPEG or PNG data image.
- The image goes to the AI service but is **not stored**: the saved history
  only says "[Skärmbild bifogad – sparas inte]". Follow-up questions in the
  same conversation therefore no longer include the picture.
- Each screenshot is written to the console log with the technician's ID and
  the session.
- It needs a model that understands images; the Claude models do.

Screenshots show whatever is on the user's screen, so they carry more personal
data than typed questions. Cover them in the GDPR assessment before switching
them on.

**Providers.** *Add provider* and pick the type; the form then asks only for
what that type needs:
- **Claude (Anthropic)** and **OpenAI**: the API key. A base URL is only for a
  proxy or gateway (under *Advanced settings*).
- **Azure OpenAI**: the resource name (`<resource>.openai.azure.com`) and key;
  the model is the deployment name. An endpoint URL and API version are
  optional.
- **Ollama**: the server URL, prefilled with `http://host.docker.internal:11434/v1`
  (Ollama on the Docker host).
- **OpenAI-compatible**: any other server with an OpenAI-style API (vLLM,
  LM Studio, LiteLLM, Mistral, Groq…): its URL and, if needed, a key.

A stored API key shows as a masked field marked *Saved*; an empty field means
no key is stored. Keys are encrypted (with a key derived from `INTERNAL_KEY`)
and never sent to the browser. Several providers, even two of the same type,
can be configured at once; technicians pick the model in the panel. Another
provider (AWS Bedrock, Google Vertex) is one `@ai-sdk/...` package and one case
in `web/src/lib/server/ai/config.ts`.

**Storage and limits**

- Conversations are stored per technician in MariaDB (`ai_conversations`,
  `ai_messages`), with token counts, and deleted after the configured number
  of days (default 30). Technicians only ever see their own.
- *Questions per technician and hour* (default 60),
  counted in the database, so it holds across several servers.
- *Max. answer length* (default 2000 tokens) caps each answer, and a
  question is at most 8,000 characters.

**Data protection.** Questions are sent to the chosen AI service. With the
Claude API they are processed by Anthropic, largely outside the EU. Before
switching it on, make sure a data processing agreement (DPA) is in place and
that the processing is covered by your GDPR assessment. Instruct technicians
not to paste personal data or passwords; the panel and the system prompt
remind them. If data must stay in the EU, use Claude through AWS Bedrock or
Google Vertex in an EU region, or a local model (Ollama).

**Known limits:** no files other than a screenshot; no "regenerate" (ask
again instead); the model sees the last 40 messages of a conversation.

## Driftinformation (messages to clients)

Administrators can send short operational messages from the **Driftinformation**
tab. They appear on the clients as a small popup in the bottom-right corner
with the logo, the text, the sender (Administration → General, default "IT")
and the time. Popups never take keyboard focus and stay until the user clicks
X.

- Target: all clients (default) or selected client groups.
- Validity (1–72 h, default 8 h): clients that are off or not signed in get the
  message when they connect, as long as it is still valid. A message is never
  shown twice to the same Windows user.
- Plain text only, at most 500 characters. Every message is listed with sender,
  recipients and how many clients received it, and can be withdrawn, which closes
  it on screens that still show it.
- The user chooses in the Hoppa app (**Driftinformation**) whether to show
  messages at all (default on) and whether popups close automatically after
  30 s, 60 s or 2 min (default: stay until closed). The choice is stored per
  Windows user in `%LOCALAPPDATA%\Hoppa\notices.json`. Messages that arrive
  while popups are turned off are not shown later.

## Multiple monitors

The viewer shows one button per monitor ("Skärm 1", "Skärm 2", ... numbered as
in Windows display settings) plus "Alla skärmar", which shows the whole desktop
across all monitors. Monitors that are connected or rearranged during a session
are picked up within a few seconds.

## Language and branding

The console and the Hoppa app are in English and Swedish; server logs stay in
English for IT staff. Name, logo, colours and default language come from the
brand folder (`docs/branding.md`), more languages from `docs/translations.md`.

## Known limits

- Windows agents only (the server and console run anywhere).
- Attended access only: someone must read out the PIN. There is no unattended
  access or permanent password.
- No file transfer, audio, or multi-viewer sessions.
- The agent follows the physical console session; RDP sessions on the
  workstation are not shared.
- JPEG tiles over WebSocket are sized for LAN use, not for slow WAN links.

## License

Copyright (C) 2026 Martin Thollander

Licensed under the GNU Affero General Public License, version 3
(AGPL-3.0-only). See [LICENSE](LICENSE).
