import js from '@eslint/js'
import { defineConfig } from 'eslint/config'
import a11y from 'eslint-plugin-jsx-a11y'
import hooks from 'eslint-plugin-react-hooks'
import ts from 'typescript-eslint'

const forbid = (files, regex, message) => ({ files: [files], rules: { 'no-restricted-imports': ['error', { patterns: [{ regex, message }] }] } })

export default defineConfig(
  { ignores: ['dist'] },
  {
    files: ['**/*.{ts,tsx}'],
    extends: [js.configs.recommended, ts.configs.recommended, hooks.configs.flat.recommended, a11y.flatConfigs.recommended],
  },
  forbid('src/features/**', '^\\.\\./(?!\\.\\.)[^/]+/', 'Use another feature only through its index.ts.'),
  forbid('src/ui/**', '^\\.\\./(features|api|demo)/', 'Components in ui know no data and no feature.'),
)
