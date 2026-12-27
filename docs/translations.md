# Translations

Hoppa is in English, with Swedish included. Every text people see is
translated: the web console, the server's messages, and the agent on users'
computers (window, tray, popups, shortcuts). Logs stay in English.

## Language packs

A language pack is one JSON file per language, with one section per part of
Hoppa:

```json
{
  "_meta": { "name": "Suomi", "locale": "fi-FI" },
  "web":    { "nav": { "addressBook": "Osoitekirja" } },
  "server": { "connect": { "wrongPin": "Väärä PIN-koodi" } },
  "agent":  { "tray": { "newPin": "Uusi PIN-koodi" } }
}
```

- `_meta.name` is the language's name in the language itself (shown in the
  language menu), `_meta.locale` the BCP 47 tag used for dates and numbers.
- Keys are nested by area. Anything a pack leaves out shows in English, so a
  pack can be partial.
- Plurals follow [i18next](https://www.i18next.com/translation-function/plurals):
  `devices_one` / `devices_other` (and `_few`, `_many` … where the language
  needs them).
- `{{name}}` placeholders must stay as they are; `<link>…</link>` marks the
  part of a sentence that is a link. `{{app}}` (agent) is the user's program,
  `{{product}}` the product name.

## Making a new language

From the server repository's `web/` folder (with the agent repository checked
out next to it, so its texts are included):

```sh
npm run i18n -- template > fi.json        # every English text, all three sections
# translate the values in fi.json (not the keys); set _meta
npm run i18n -- missing fi.json            # what is still untranslated
```

Then use it in one of two ways:

1. **For your organisation only, no rebuild:** put `fi.json` in your brand
   folder's `locales/` (see [branding.md](branding.md)) and restart the
   containers. The language appears in **My profile > Language**. The `agent`
   section is used the next time you build the agent with that brand.
2. **For everyone, as part of Hoppa:** split the file into the three built-in
   catalogs and send a pull request: the `web` section to
   `web/src/locales/fi.json`, `server` to `server/core/locales/fi.json`, and
   `agent` to `i18n/locales/fi.json` in the agent repository (each with the
   same `_meta`). Register the web file in `web/src/lib/server/i18n.ts`
   (`builtin`) and, for dates in the admin pickers, the MUI locale in
   `web/src/app/theme.ts`.

`npm run lint` runs `npm run i18n -- check`, which fails if a built-in
language lacks a key English has (or has one English does not), or if the
code uses a key that does not exist.

## Changing wording

The same files change existing texts. A brand folder with

```json
// locales/en.json
{ "web": { "nav": { "notices": "Service status" } } }
```

renames "Service notices" in English only; other keys and languages are
untouched.

## Which language is used

- **Console:** the user's choice in **My profile** (stored in their profile,
  so it follows them), otherwise the brand's `defaultLanguage`, otherwise the
  browser's language, otherwise English. Server messages follow the console.
- **AI assistant:** answers in the technician's console language.
- **Agent:** the brand's `agent.language` if set (forced), otherwise the
  Windows display language, otherwise English.
- **Messages from the agent to the technician's viewer** (for example
  "Ctrl+Alt+Del requires the service") are translated in the viewer, into the
  technician's language.

Editing translations in the web interface is not supported: translations are
files, so they can be reviewed, versioned and kept in step with new versions.
