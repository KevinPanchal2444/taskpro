// Turns tokens.json into CSS and Dart, and checks every contrast it promises.
//   node tokens.mjs          writes the CSS of the web app and the Dart file of the apps
//   node tokens.mjs --check  writes nothing; fails if a file is out of date or a contrast too low
import { readFileSync, writeFileSync } from 'node:fs'

const here = new URL('./', import.meta.url)
const t = JSON.parse(readFileSync(new URL('tokens.json', here), 'utf8'))
const themes = ['light', 'dark']

const luminance = hex => {
  const [r, g, b] = [1, 3, 5].map(i => parseInt(hex.slice(i, i + 2), 16) / 255)
    .map(v => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4))
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}
export const contrast = (a, b) => {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x)
  return (hi + 0.05) / (lo + 0.05)
}

export function check() {
  const bad = []
  let lowest = {}, pairs = 0
  for (const [name, v] of Object.entries({ ...t.colours, ...t.swatches }))
    for (const th of themes) if (!/^#[0-9a-f]{6}$/.test(v[th] ?? '')) bad.push(`${name}: ${th} is missing or not a colour`)
  if (bad.length) return { bad, lowest, pairs }
  for (const [limit, list] of Object.entries(t.contrast))
    for (const [front, back] of list)
      for (const th of themes) {
        const fronts = front === 'swatches' ? Object.entries(t.swatches) : [[front, t.colours[front]]]
        for (const [name, v] of fronts) {
          if (!v || !t.colours[back]) { bad.push(`unknown colour in ${front} on ${back}`); continue }
          const c = contrast(v[th], t.colours[back][th]); pairs++
          if (c < +limit) bad.push(`${th}: ${name} on ${back} reaches ${c.toFixed(2)}, needs ${limit}`)
          if (c < (lowest[limit]?.c ?? 99)) lowest[limit] = { c, th, name, back }
        }
      }
  return { bad, lowest, pairs }
}

const camel = s => s.replace(/-(\w)/g, (_, c) => c.toUpperCase())
const px = n => (n === 0 ? '0' : `${n / 16}rem`)
const cssColours = th => [
  ...Object.entries(t.colours).map(([k, v]) => `  --${k}: ${v[th]};`),
  ...Object.entries(t.swatches).map(([k, v]) => `  --swatch-${k}: ${v[th]};`),
  ...Object.entries(t.shadows).map(([k, l]) => `  --shadow-${k}: ${l.map(([y, blur, spread, a, b]) => `0 ${y}px ${blur}px ${spread}px rgb(${th === 'dark' ? '0 0 0' : '8 32 37'} / ${th === 'dark' ? b : a})`).join(', ')};`),
].join('\n')

const css = `/* Made by tokens.mjs from tokens.json. Do not edit. */
:root {
  color-scheme: light;
${cssColours('light')}
${Object.entries(t.sizes).map(([k, v]) => `  --${k}: ${px(v)};`).join('\n')}
${Object.entries(t.times).map(([k, v]) => `  --time-${k}: ${v}ms;`).join('\n')}
${Object.entries(t.curves).map(([k, v]) => `  --curve-${k}: cubic-bezier(${v.join(', ')});`).join('\n')}
${Object.entries(t.fonts).map(([k, v]) => `  --${k}: ${v.web};`).join('\n')}
}
/* Not on paper, which is white. */
@media screen {
  :root[data-theme="dark"] {
    color-scheme: dark;
${cssColours('dark').replace(/^/gm, '  ')}
  }
}
@media screen and (prefers-color-scheme: dark) {
  :root:not([data-theme]) {
    color-scheme: dark;
${cssColours('dark').replace(/^/gm, '  ')}
  }
}
`
const dartColour = hex => `Color(0xFF${hex.slice(1).toUpperCase()})`
const all = { ...t.colours, ...Object.fromEntries(Object.entries(t.swatches).map(([k, v]) => [`swatch-${k}`, v])) }
const dart = `// Made by tokens.mjs from tokens.json. Do not edit.
import 'package:flutter/painting.dart' show BoxShadow, Color, Offset;
import 'package:flutter/animation.dart' show Cubic;

class Colours {
  const Colours._({
${Object.keys(all).map(k => `    required this.${camel(k)},`).join('\n')}
  });

${Object.keys(all).map(k => `  final Color ${camel(k)};`).join('\n')}

${themes.map(th => `  static const ${th} = Colours._(\n${Object.entries(all).map(([k, v]) => `    ${camel(k)}: ${dartColour(v[th])},`).join('\n')}\n  );`).join('\n\n')}
}

abstract final class Sizes {
${Object.entries(t.sizes).map(([k, v]) => `  static const double ${camel(k)} = ${v};`).join('\n')}
}

abstract final class Times {
${Object.entries(t.times).map(([k, v]) => `  static const ${camel(k)} = Duration(milliseconds: ${v});`).join('\n')}
}

abstract final class Moves {
${Object.entries(t.curves).map(([k, v]) => `  static const ${camel(k)} = Cubic(${v.join(', ')});`).join('\n')}
}

abstract final class Fonts {
${Object.entries(t.fonts).map(([k, v]) => `  static const ${camel(k)} = '${v.family}';`).join('\n')}
}

abstract final class Shadows {
${themes.flatMap((th, i) => Object.entries(t.shadows).map(([k, l]) => `  static const ${camel(`${th}-${k}`)} = [\n${l.map(([y, blur, spread, ...a]) => `    BoxShadow(offset: Offset(0, ${y}), blurRadius: ${blur}, spreadRadius: ${spread}, color: Color(0x${Math.round(a[i] * 255).toString(16).toUpperCase().padStart(2, '0')}${i ? '000000' : '082025'})),`).join('\n')}\n  ];`)).join('\n')}
}
`
export const files = { '../web/src/styles/tokens.css': css, '../app/lib/ui/core/tokens.dart': dart }
export function outdated() {
  return Object.entries(files).filter(([f, text]) => {
    try { return readFileSync(new URL(f, here), 'utf8').replace(/\r\n/g, '\n') !== text } catch { return true }
  }).map(([f]) => f)
}

if (process.argv[1]?.replace(/\\/g, '/').endsWith('design/tokens.mjs')) {
  const { bad, lowest, pairs } = check()
  if (!process.argv.includes('--check')) for (const [f, text] of Object.entries(files)) writeFileSync(new URL(f, here), text)
  for (const f of outdated()) bad.push(`${f} is out of date: run node tokens.mjs`)
  for (const [limit, l] of Object.entries(lowest)) console.log(`limit ${limit}: lowest is ${l.c.toFixed(2)} (${l.th}, ${l.name} on ${l.back})`)
  console.log(bad.length ? bad.join('\n') : `${pairs} pairs checked, all pass`)
  process.exit(bad.length ? 1 : 0)
}
