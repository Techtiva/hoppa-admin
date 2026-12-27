#!/usr/bin/env node
// Translation tool (docs/translations.md).
//
//   node scripts/i18n.mjs check              built-in languages complete, every t('key') in the code exists
//   node scripts/i18n.mjs template > xx.json  an English language pack (web, server, agent) to translate
//   node scripts/i18n.mjs missing xx.json     keys a language pack still lacks, compared with English
//
// A language pack is one JSON file: { "_meta": { "name", "locale" }, "web": {...}, "server": {...}, "agent": {...} }.
import { existsSync, readdirSync, readFileSync, statSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const web = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const sections = {
  web: path.join(web, 'src', 'locales'),
  server: path.join(web, '..', 'server', 'core', 'locales'),
  // The agent lives in its own repository; found when it is checked out next to this one.
  agent: path.join(web, '..', '..', 'hoppa-agent', 'i18n', 'locales'),
};

const read = (file) => JSON.parse(readFileSync(file, 'utf8'));

/** Flattens a message tree to dotted keys, without _meta and plural suffixes merged. */
function flatten(tree, prefix = '', out = new Map()) {
  for (const [k, v] of Object.entries(tree)) {
    if (k === '_meta') continue;
    const key = prefix ? `${prefix}.${k}` : k;
    if (typeof v === 'string') out.set(key, v);
    else if (v && typeof v === 'object') flatten(v, key, out);
  }
  return out;
}

const plural = /_(zero|one|two|few|many|other)$/;
const baseKey = (k) => k.replace(plural, '');

function builtinLanguages(dir) {
  return existsSync(dir) ? readdirSync(dir).filter((f) => /^[a-z]{2}(-[A-Z]{2})?\.json$/.test(f)).map((f) => f.slice(0, -5)) : [];
}

function sourceFiles(dir, out = []) {
  for (const f of readdirSync(dir)) {
    const p = path.join(dir, f);
    if (statSync(p).isDirectory()) sourceFiles(p, out);
    else if (/\.(tsx?|mjs)$/.test(f)) out.push(p);
  }
  return out;
}

function check() {
  let problems = 0;
  const fail = (msg) => { problems++; console.error(`✗ ${msg}`); };

  for (const [section, dir] of Object.entries(sections)) {
    const langs = builtinLanguages(dir);
    if (!langs.includes('en')) continue;
    const en = flatten(read(path.join(dir, 'en.json')));
    for (const lang of langs.filter((l) => l !== 'en')) {
      const other = flatten(read(path.join(dir, `${lang}.json`)));
      const otherBases = new Set([...other.keys()].map(baseKey));
      const enBases = new Set([...en.keys()].map(baseKey));
      for (const k of enBases) if (!otherBases.has(k)) fail(`${section}/${lang}.json lacks ${k}`);
      for (const k of otherBases) if (!enBases.has(k)) fail(`${section}/${lang}.json has ${k}, which en.json does not`);
    }
    console.log(`${section}: ${new Set([...en.keys()].map(baseKey)).size} keys, languages ${langs.join(', ')}`);
  }

  // Every literal key the web code uses must exist in English.
  const en = new Set([...flatten(read(path.join(sections.web, 'en.json'))).keys()].map(baseKey));
  const used = /\bt\(\s*'([a-zA-Z0-9_.]+)'|i18nKey="([a-zA-Z0-9_.]+)"/g;
  for (const file of sourceFiles(path.join(web, 'src'))) {
    const src = readFileSync(file, 'utf8');
    for (const m of src.matchAll(used)) {
      const key = m[1] ?? m[2];
      if (!en.has(key)) fail(`${path.relative(web, file)} uses t('${key}'), which is not in en.json`);
    }
  }
  if (problems) {
    console.error(`\n${problems} problem(s).`);
    process.exit(1);
  }
  console.log('Translations OK.');
}

function template() {
  const pack = { _meta: { name: 'Language name in the language itself', locale: 'xx-XX' } };
  for (const [section, dir] of Object.entries(sections)) {
    const file = path.join(dir, 'en.json');
    if (!existsSync(file)) continue;
    const { _meta, ...messages } = read(file);
    pack[section] = messages;
  }
  process.stdout.write(JSON.stringify(pack, null, 2) + '\n');
}

function missing(file) {
  const pack = read(file);
  let n = 0;
  for (const [section, dir] of Object.entries(sections)) {
    const enFile = path.join(dir, 'en.json');
    if (!existsSync(enFile)) continue;
    const have = new Set([...flatten(pack[section] ?? {}).keys()].map(baseKey));
    for (const [k, v] of flatten(read(enFile))) {
      const base = baseKey(k);
      if (have.has(base)) continue; // plural forms of one key are reported once
      console.log(`${section}.${base}\t${v}`);
      have.add(base);
      n++;
    }
  }
  console.error(n ? `\n${n} key(s) missing; they show in English until translated.` : 'Complete.');
}

const [cmd, arg] = process.argv.slice(2);
if (cmd === 'check') check();
else if (cmd === 'template') template();
else if (cmd === 'missing' && arg) missing(arg);
else {
  console.error('usage: i18n.mjs check | template | missing <pack.json>');
  process.exit(2);
}
