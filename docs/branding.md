# Branding

Hoppa ships with a neutral brand. To show your own name, logo and colours,
make a brand folder and point the console at it. The images are the same for
everyone: changing the brand needs a container restart, not a rebuild.

## The brand folder

```
my-brand/
  brand.json      required
  logo.svg        your product mark, square (shown at 22–96 px)
  org-logo.svg    optional: your organisation's logo or crest (svg/png)
  favicon.ico     optional: browser tab icon (default: logo.svg)
  locales/        optional: language packs and changed wording (translations.md)
```

The same folder brands the console, the server's messages and, when the
agent is built with it, the agent.

`brand.json`. Every field is optional; anything left out comes from the
default brand (`web/brand/default/brand.json`):

```json
{
  "name": "Contoso",
  "nameAccent": "Remote",
  "tagline": "IT support",
  "appName": "Contoso Helper",
  "organization": "Contoso Ltd",
  "colors": {
    "primary": "#0B6E4F", "primaryDark": "#08513A",
    "secondary": "#2E86AB", "secondaryLight": "#9BD1E5",
    "warning": "#B08900", "warningLight": "#FFE8A3",
    "divider": "#D0D7E2"
  },
  "orgLogo": "org-logo.svg",
  "favicon": "favicon.ico",
  "defaultLanguage": "en"
}
```

| Field | Used for |
|---|---|
| `name`, `nameAccent` | The wordmark: `name` in the text colour, `nameAccent` in the primary colour ("Contoso**Remote**"). Together they are the product name in titles and messages. |
| `tagline` | Small capitals under the wordmark; empty for none. |
| `appName` | What the program on users' computers is called, so technicians can tell users where to find their ID and PIN. Empty: the product name. |
| `organization` | Alt text of `orgLogo`; the AI assistant is told it works for this organisation. Empty for none. |
| `colors` | `#rrggbb`. `primary` is buttons, links, the top bar and table headers (`primaryDark` in light mode); `secondary` is success/info; `warningLight` is the background of warning boxes; `divider` is borders in light mode. Dark mode keeps its own neutral backgrounds. |
| `orgLogo` | File name in the folder, shown left of the product logo on the sign-in page and in the top bar; `null` for none. |
| `favicon` | File name in the folder; `null` uses `logo.svg`. |
| `defaultLanguage` | Language of the interface (`en`, `sv`). |

Only `logo.svg` and the files named in `orgLogo` and `favicon` are served (at
`/brand/<file>`); nothing else in the folder is reachable from the web.
Invalid values make the console fall back to the default brand and log why
(`docker compose logs web`).

## Using it

Put the folder on the server and set its path in `.env`:

```
BRAND_PATH=../my-brand
```

then `docker compose up -d web`. Docker mounts the folder read-only into the
console container (`/brand`).

Keep logos you may not publish, such as a municipal crest, in your own brand
folder or a private repository, not in a fork of Hoppa.

## Windows agent

The agent's names, icons and installer are compiled in, so the agent is
branded when it is built: `scripts\build.ps1 -Brand ..\my-brand` in the agent
repository (see its README). It reads the `colors`, `name`, `nameAccent`,
`appName` and `organization` above, the `locales/` packs (their `agent`
sections), and an `agent` section:

```json
"agent": {
  "appName": "Contoso Helper",
  "serviceName": "ContosoRemoteAgent",
  "dirName": "ContosoRemote",
  "startMenuFolder": "Contoso",
  "agentExe": "contoso-agent.exe",
  "appExe": "contoso-helper.exe",
  "language": "",
  "icon": "logo.svg",
  "upgradeCode": "6F1C0B6A-1E8D-4B7C-9A61-2D3E4F5A6B7C"
}
```

| Field | Used for |
|---|---|
| `appName` | The user's program: window title, tray, Start menu and desktop shortcut. Default: the top-level `appName`, else the product name. |
| `serviceName` | Windows service. |
| `dirName` | Folder under Program Files, ProgramData and %LOCALAPPDATA%. |
| `startMenuFolder` | Start menu folder holding the shortcut. |
| `agentExe`, `appExe` | Installed file names; the MSI is named after `agentExe`. |
| `language` | Force the agent's language (e.g. `sv`); empty follows the Windows display language. |
| `icon` | SVG rendered to the tray and exe icons. Default: `logo.svg`. |
| `upgradeCode` | **Required, a GUID of your own** (`[guid]::NewGuid()` in PowerShell). It identifies your MSI, so new versions replace old ones. |

Choose these once. Changing `upgradeCode`, `serviceName`, `dirName` or the
exe names after you have deployed agents stops new versions from upgrading
the installed ones in place.
