import { readFileSync } from 'node:fs'
import js from '@eslint/js'
import { defineConfig } from 'eslint/config'
import a11y from 'eslint-plugin-jsx-a11y'
import hooks from 'eslint-plugin-react-hooks'
import { __unstable__loadDesignSystem as loadTailwind } from 'tailwindcss'
import ts from 'typescript-eslint'

const forbid = (files, regex, message) => ({ files: [files], rules: { 'no-restricted-imports': ['error', { patterns: [{ regex, message }] }] } })

const byHand = 'Colours come from design/tokens.json: write var(--name).'
const names = 'white|black|gray|grey|red|green|blue|yellow|orange|purple|pink|brown|cyan|teal|navy|silver|gold|violet|magenta|maroon|olive|lime|aqua|beige'
const value = '#([0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})\\b|\\b(rgba?|hsla?|hwb|lab|lch|oklab|oklch|color)\\('
const colour = `${value}|(?<![-\\w])(${names})(?![-\\w])` // but not --swatch-red

/** ESLint reads no CSS. This looks for colours in it and hands nothing on. */
const colours = {
  text: '',
  preprocess: text => {
    colours.text = text
    return []
  },
  postprocess: () =>
    colours.text
      .replace(/\/\*.*?\*\//gs, comment => comment.replace(/[^\n]/g, ' '))
      .split('\n')
      .flatMap((line, at) =>
        [...line.matchAll(new RegExp(colour, 'gi'))].map(found => ({
          ruleId: 'colours/by-hand',
          severity: 2,
          line: at + 1,
          column: found.index + 1,
          message: `${found[0]}: ${byHand}`,
        })),
      ),
}

const read = file => readFileSync(new URL(file, import.meta.url), 'utf8')
const tailwind = await loadTailwind(read('src/styles/theme.css'), {
  loadStylesheet: async id => ({ path: id, base: '', content: read(`node_modules/${id}`) }),
})
const variables = new Set([...read('src/styles/tokens.css').matchAll(/(--[-\w]+):/g)].map(found => found[1]))
const ours = /^--(at|c|x|y|radix-[-\w]+)$/ // set by a style attribute or by Radix

const wrongClass = name => {
  if (/^(group|peer)(\/\w+)?$/.test(name)) return // only marks an element for others
  if (!tailwind.candidatesToCss([name])[0]) return `Tailwind knows no class "${name}". Its names are in src/styles/theme.css.`
  const written = new RegExp(colour, 'i').exec(name.match(/[[(].*[\])]/)?.[0].replace(/_/g, ' ').replace('color-mix(', '') ?? '')
  if (written) return `${name}: ${byHand}`
  const unknown = [...name.matchAll(/--[-\w]+/g)].find(([v]) => !variables.has(v) && !ours.test(v))
  if (unknown) return `${name}: ${unknown[0]} is not in tokens.css.`
}

/**
 * Tailwind makes no style for a class that it does not know, and says nothing. It also reads the files as text, so a class
 * must stand there whole. Classes may stand in className and in constants whose names end in Class or Looks.
 */
const classes = {
  meta: { type: 'problem', schema: [] },
  create: context => {
    const holds = /(^className|Class|Looks)$/
    const look = node => {
      const see = (text, start, end) => {
        if (start && /^\S/.test(text)) context.report({ node, message: 'Write the class whole, with a space before it: Tailwind reads this file as text.' })
        if (end && /\S$/.test(text)) context.report({ node, message: 'Write the class whole, with a space after it: Tailwind reads this file as text.' })
        for (const name of text.split(/\s+/).filter(Boolean)) {
          const message = wrongClass(name)
          if (message) context.report({ node, message })
        }
      }
      switch (node?.type) {
        case undefined:
        case 'JSXEmptyExpression':
          return
        case 'Literal':
          return typeof node.value === 'string' && see(node.value)
        case 'TemplateLiteral':
          node.quasis.forEach((q, at) => see(q.value.cooked, at > 0, at < node.expressions.length))
          return node.expressions.forEach(look)
        case 'JSXExpressionContainer':
        case 'TSAsExpression':
        case 'TSSatisfiesExpression':
          return look(node.expression)
        case 'ConditionalExpression':
          return [node.consequent, node.alternate].forEach(look)
        case 'LogicalExpression':
          return [node.left, node.right].forEach(look)
        case 'ObjectExpression':
          return node.properties.forEach(p => look(p.value))
        case 'MemberExpression':
          return look(node.object)
        case 'Identifier':
          if (node.name === 'undefined' || holds.test(node.name)) return
      }
      context.report({ node, message: 'Write classes as text, or give the constant that holds them a name that ends in Class or Looks.' })
    }
    return {
      JSXAttribute: node => holds.test(node.name.name) && look(node.value),
      VariableDeclarator: node => holds.test(node.id.name) && node.init && look(node.init),
      AssignmentPattern: node => holds.test(node.left.name) && look(node.right),
    }
  },
}

const letters = '/\\p{L}/u'
const spoken = '/^(aria-label|aria-description|aria-roledescription|aria-valuetext|alt|title|placeholder|label|help|wrong|what|failed|text|margin|action|place)$/'
const text = 'Texts belong to src/i18n/en.json.'
const noText = [
  `JSXText[value=${letters}]`,
  `JSXAttribute[name.name=${spoken}] > Literal[value=${letters}]`,
  `JSXAttribute[name.name=${spoken}] > JSXExpressionContainer :matches(Literal[value=${letters}], TemplateElement[value.raw=${letters}]):not(CallExpression *, JSXAttribute JSXAttribute *, BinaryExpression *)`,
  `:matches(JSXElement, JSXFragment) > JSXExpressionContainer :matches(Literal[value=${letters}], TemplateElement[value.raw=${letters}]):not(CallExpression *, JSXAttribute *, BinaryExpression *)`,
  `JSXOpeningElement[name.name=/^(IconButton|Entry|Menu|ChoiceMenu|Face)$/] > JSXAttribute[name.name=name] > Literal[value=${letters}]`,
  `CallExpression[callee.name=/^(say|complain|announce)$/] > :matches(Literal, TemplateLiteral)`,
].map(selector => ({ selector, message: text }))

// In code `red` alone is also one of our swatches, so the names count only where the browser would take them.
const colourInCode = [
  `Literal[value=/${value}/i]`,
  `TemplateElement[value.raw=/${value}/i]`,
  `JSXAttribute[name.name=/^(style|fill|stroke|color)$/] Literal[value=/${colour}/i]`,
].map(selector => ({ selector, message: byHand }))
const restrict = (...rules) => ({ 'no-restricted-syntax': ['error', ...rules] })

const examples = ['**/*.stories.tsx', '**/*.test.{ts,tsx}']
// The pages of the prototype keep their texts and their invented data until they are built for real: people in P1-12, the others in phase 2.
const prototype = ['src/demo/**', 'src/features/{board,people,phone,tasks}/**']

export default defineConfig(
  { ignores: ['dist', 'storybook-static'] },
  {
    files: ['**/*.{ts,tsx}'],
    extends: [js.configs.recommended, ts.configs.recommended, hooks.configs.flat.recommended, a11y.flatConfigs.recommended],
  },
  { files: ['**/*.tsx'], plugins: { classes: { rules: { known: classes } } }, rules: { 'classes/known': 'error' } },
  { files: ['src/**/*.tsx'], rules: restrict(...colourInCode, ...noText) },
  { files: [...examples, ...prototype], rules: restrict(...colourInCode) },
  { files: ['**/*.css'], ignores: ['src/styles/tokens.css'], processor: colours },
  forbid('src/features/**', '^\\.\\./(?!\\.\\.)[^/]+/', 'Use another feature only through its index.ts.'),
  forbid('src/ui/**', '^\\.\\./(features|api|demo)/', 'Components in ui know no data and no feature.'),
)
