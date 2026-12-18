import js from '@eslint/js'
import globals from 'globals'
import tseslint from 'typescript-eslint'
import reactHooks from 'eslint-plugin-react-hooks'

// ADR-001 的依賴方向，以目錄限制靜態匯入。動態匯入與重新匯出由程式審查檢查。
const noUi = [
  {group: ['react', 'react-dom', 'react-dom/*', 'react/*', 'vue', 'vue/*'], message: 'core 與 api 不得依賴 UI 框架。'},
  {group: ['@ark-ui/*', '@tanstack/*'], message: 'core 與 api 不得依賴元件庫、路由器或查詢庫。'},
]
const noArk = [
  {group: ['@ark-ui/*'], message: 'Ark UI 只能在 src/ui 匯入；請在 ui 層包成產品元件。'},
]

export default tseslint.config(
  {ignores: ['dist', 'node_modules', 'coverage', 'src/api/schema.gen.ts']},
  js.configs.recommended,
  ...tseslint.configs.recommended,
  {
    files: ['**/*.{ts,tsx,mts}'],
    languageOptions: {globals: {...globals.browser}},
  },
  {
    files: ['src/**/*.{ts,tsx}'],
    plugins: {'react-hooks': reactHooks},
    rules: reactHooks.configs.recommended.rules,
  },
  {files: ['src/core/**'], rules: {'no-restricted-imports': ['error', {patterns: noUi}]}},
  {files: ['src/api/**'], rules: {'no-restricted-imports': ['error', {patterns: noUi}]}},
  {files: ['src/features/**', 'src/viewers/**'], rules: {'no-restricted-imports': ['error', {patterns: noArk}]}},
  {files: ['vite.config.ts', 'eslint.config.js'], languageOptions: {globals: {...globals.node}}},
)
