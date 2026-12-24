import js from '@eslint/js'
import globals from 'globals'
import tseslint from 'typescript-eslint'
import reactHooks from 'eslint-plugin-react-hooks'

// ADR-001 的依賴方向。限制看的是匯入路徑（含 ../ 開頭的相對路徑），不只是套件名稱：
// 層之間不能互相往上依賴，例如 core 不能 import '../features/queries.ts'。
// 檢查是否真的會擋，見 src/boundaries.test.ts。
const layer = (name) => [`**/${name}`, `**/${name}/**`]
const upper = {
  features: layer('features'),
  viewers: layer('viewers'),
  ui: layer('ui'),
  api: layer('api'),
  router: ['**/router', '**/router.*'],
}
const frameworks = {group: ['react', 'react/*', 'react-dom', 'react-dom/*', 'vue', 'vue/*'], message: '這一層不得依賴 UI 框架。'}
const libraries = {group: ['@ark-ui/*', '@tanstack/*'], message: '這一層不得依賴元件庫、路由器或查詢庫。'}
const noArk = {group: ['@ark-ui/*'], message: 'Ark UI 只能在 src/ui 匯入；請在 ui 層包成產品元件。'}
// ui 是產品元件，不知道路由與資料：連結用一般的 <a>，由頁面層決定要不要接路由器；請求與快取更不屬於這一層。
const noTanstack = {group: ['@tanstack/*'], message: 'ui 不得依賴路由器或查詢庫（@tanstack/*）；需要導覽時由頁面層傳進來。'}
const above = (names, why) => ({group: names.flatMap((n) => upper[n]), message: why})
// core 只准用 api 層「產生出來的型別」（schema.gen.ts 只有型別，沒有執行期程式）；api 的其他檔案一律不行。
const apiExceptTypes = {regex: '(^|/)api(/(?!(tracker/)?schema\\.gen\\.ts$).*)?$', message: 'core 只能 import type 契約產生的 schema.gen.ts，不得依賴 api 層的其他檔案。'}

const restrict = (...patterns) => ({'no-restricted-imports': ['error', {patterns}]})

export default tseslint.config(
  {ignores: ['dist', 'node_modules', 'coverage', 'src/api/schema.gen.ts', 'src/api/tracker/schema.gen.ts']},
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
  // core：純 TypeScript，不依賴任何其他層、框架或元件庫。
  {
    files: ['src/core/**'],
    rules: restrict(frameworks, libraries, above(['features', 'viewers', 'ui', 'router'], 'core 是最底層，不得依賴其他層。'), apiExceptTypes),
  },
  // api：只依賴 core。
  {
    files: ['src/api/**'],
    rules: restrict(frameworks, libraries, above(['features', 'viewers', 'ui', 'router'], 'api 只能依賴 core。')),
  },
  // ui：產品元件，不得知道資料與頁面。
  {
    files: ['src/ui/**'],
    rules: restrict(noTanstack, above(['features', 'viewers', 'api', 'router'], 'ui 不得依賴頁面、檢視器或請求層。')),
  },
  // viewers：不得依賴頁面與路由，也不得直接用 Ark UI。
  {
    files: ['src/viewers/**'],
    rules: restrict(noArk, above(['features', 'router'], 'viewers 不得依賴頁面與路由。')),
  },
  // features：頁面與路由，不得直接用 Ark UI。
  {
    files: ['src/features/**'],
    rules: restrict(noArk, above(['router'], 'features 不得反過來依賴路由表。')),
  },
  {files: ['vite.config.ts', 'eslint.config.js', 'playwright.config.ts', 'e2e/**', 'scripts/**'], languageOptions: {globals: {...globals.node}}},
)
