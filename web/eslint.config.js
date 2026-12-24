import js from '@eslint/js'
import { defineConfig } from 'eslint/config'
import a11y from 'eslint-plugin-jsx-a11y'
import hooks from 'eslint-plugin-react-hooks'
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
  { files: ['src/**/*.tsx'], rules: restrict(...colourInCode, ...noText) },
  { files: [...examples, ...prototype], rules: restrict(...colourInCode) },
  { files: ['**/*.css'], ignores: ['src/styles/tokens.css'], processor: colours },
  forbid('src/features/**', '^\\.\\./(?!\\.\\.)[^/]+/', 'Use another feature only through its index.ts.'),
  forbid('src/ui/**', '^\\.\\./(features|api|demo)/', 'Components in ui know no data and no feature.'),
)
