// The project's public page, web/pages/, published at https://kipit-labs.github.io/kipitrek/ (.github/workflows/pages.yml):
// the built home page for people who don't have a server yet. The ways to sign in become the demo (src/demo) and how to install, and
// links go under /kipitrek/, French in /kipitrek/fr/. Run it after pnpm build. It fails when the home page no longer has
// what it replaces.
import { copyFile, mkdir, readFile, rm, writeFile } from 'node:fs/promises'
import path from 'node:path'

const base = '/kipitrek/'
const site = `https://kipit-labs.github.io${base}`
const repo = 'https://github.com/kipit-labs/kipitrek'
const dist = path.resolve(import.meta.dirname, '../dist')
const out = path.resolve(import.meta.dirname, '../pages')

const texts = {
  en: {
    dir: '',
    file: 'home.html',
    nav: 'Language and links',
    install: 'Get started',
    demo: 'Try the demo',
    closing: 'Run kipitrek on your own server, drop in your GPX or FIT files and watch the map fill up.',
  },
  fr: {
    dir: 'fr/',
    file: 'home.fr.html',
    nav: 'Langue et liens',
    install: 'Installer',
    demo: 'Essayer la démo',
    closing: 'Installez kipitrek sur votre serveur, déposez vos fichiers GPX ou FIT et regardez la carte se remplir.',
  },
}

const escape = (s) => s.replaceAll('&', '&amp;').replaceAll('"', '&quot;').replaceAll("'", '&#x27;')
/** Replaces every match, and there must be some (count of them, if given). */
function swap(html, what, by, count) {
  const found = typeof what === 'string' ? html.split(what).length - 1 : [...html.matchAll(what)].length
  if (!found || (count && found !== count)) throw new Error(`the home page has ${found} of ${what}`)
  return html.replaceAll(what, by)
}

const files = new Set(['og.png'])
/** An address of dist/ under base; its file is copied. */
const move = (file) => (files.add(file), base + file)

await rm(out, { recursive: true, force: true })
for (const [lang, { dir, file, nav, install, demo, closing }] of Object.entries(texts)) {
  const { home } = JSON.parse(await readFile(path.resolve(import.meta.dirname, `../src/locales/${lang}.json`), 'utf8'))
  let html = await readFile(path.join(dist, file), 'utf8')
  html = html.replace(/<script type="module".*?<\/script>/gs, '')
  html = html.replace(/<link rel="(manifest|modulepreload)"[^>]*>|<meta name="(apple-)?mobile-web-app[^>]*>/g, '') // not the app
  html = swap(html, /<nav([^>]*) aria-label="[^"]*"/g, `<nav$1 aria-label="${nav}"`, 1)
  html = swap(html, /<a href="\/register"([^>]*)>[^<]*<\/a>/g, `<a href="${base}demo/?lang=${lang}"$1>${demo}</a>`, 3)
  html = swap(html, /<a href="\/login"([^>]*)>[^<]*<\/a>/g, `<a href="${repo}#quick-start"$1>${install}</a>`, 3)
  html = swap(html, escape(home.closing.text), escape(closing), 1)
  for (const [l, { dir: to }] of Object.entries(texts)) html = swap(html, `href="/?lang=${l}"`, `href="${base}${to}"`, 1)
  html = swap(html, 'href="/"', `href="${base}${dir}"`, 1)
  html = swap(html, '{{APP_URL}}/og.png', `${site}og.png`)
  html = swap(html, '{{APP_URL}}/', site + dir)
  html = swap(html, /(href|src)="\/(?!kipitrek\/)([^"]+)"/g, (_, attr, asset) => `${attr}="${move(asset)}"`)
  const alternates = Object.entries(texts).map(([l, { dir: to }]) => `<link rel="alternate" hreflang="${l}" href="${site}${to}" />`)
  // A phone's header has no room for both links, which are under the title too.
  const narrow = '<style>@media (max-width: 40rem) { nav a[href$="#quick-start"] { display: none } }</style>'
  html = swap(html, '</head>', `${alternates.join('')}${narrow}</head>`, 1)
  await mkdir(path.join(out, dir), { recursive: true })
  await writeFile(path.join(out, dir, 'index.html'), html)
}
// A Set takes what is added while it is read: the fonts the stylesheets name.
for (const file of files) {
  await mkdir(path.dirname(path.join(out, file)), { recursive: true })
  if (!file.endsWith('.css')) await copyFile(path.join(dist, file), path.join(out, file))
  else {
    const css = await readFile(path.join(dist, file), 'utf8')
    await writeFile(path.join(out, file), css.replace(/url\(\/([^)]+)\)/g, (_, font) => `url(${move(font)})`))
  }
}
