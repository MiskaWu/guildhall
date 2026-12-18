// @vitest-environment node
import {ESLint} from 'eslint'
import {describe, expect, it} from 'vitest'

// 層的依賴方向要真的擋得住。每個反例都用實際的 ESLint 設定檢查：違規就必須有 no-restricted-imports。
const eslint = new ESLint()

async function violations(filePath: string, code: string): Promise<string[]> {
  const [result] = await eslint.lintText(code, {filePath})
  return (result?.messages ?? []).filter((m) => m.ruleId === 'no-restricted-imports').map((m) => m.message)
}
const imp = (from: string) => `import {x} from '${from}'\nexport const y = x\n`

describe('層的依賴方向（反例必須被擋下）', () => {
  const bad: [string, string][] = [
    ['src/core/a.ts', '../features/queries.ts'],
    ['src/core/a.ts', '../../src/features/queries.ts'],
    ['src/core/a.ts', '../ui/index.ts'],
    ['src/core/a.ts', '../ui'],
    ['src/core/a.ts', '../viewers/DocumentViewer.tsx'],
    ['src/core/a.ts', '../api/index.ts'],
    ['src/core/a.ts', '../router.tsx'],
    ['src/core/a.ts', 'react'],
    ['src/core/a.ts', '@ark-ui/react/field'],
    ['src/core/a.ts', '@tanstack/react-query'],
    ['src/api/a.ts', '../features/queries.ts'],
    ['src/api/a.ts', '../ui/index.ts'],
    ['src/api/a.ts', 'react'],
    ['src/ui/a.tsx', '../features/queries.ts'],
    ['src/ui/a.tsx', '../api/index.ts'],
    ['src/viewers/a.tsx', '../features/queries.ts'],
    ['src/viewers/a.tsx', '@ark-ui/react/field'],
    ['src/features/a.tsx', '@ark-ui/react/field'],
    ['src/features/a.tsx', '../router.tsx'],
  ]
  it.each(bad)('%s 不得匯入 %s', async (file, from) => {
    expect(await violations(file, imp(from))).not.toEqual([])
  })

  const good: [string, string][] = [
    ['src/core/a.ts', './search.ts'],
    ['src/core/a.ts', './target.mts'],
    ['src/api/a.ts', '../core/search.ts'],
    ['src/api/a.ts', 'openapi-fetch'],
    ['src/ui/a.tsx', '@ark-ui/react/field'],
    ['src/ui/a.tsx', '../core/docId.ts'],
    ['src/viewers/a.tsx', '../api/index.ts'],
    ['src/features/a.tsx', '../ui/index.ts'],
    ['src/features/a.tsx', '../api/index.ts'],
    ['src/features/a.tsx', '../core/url.ts'],
    ['src/features/a.tsx', '../viewers/DocumentViewer.tsx'],
    ['src/router.tsx', './features/Layout.tsx'],
  ]
  it.each(good)('%s 可以匯入 %s', async (file, from) => {
    expect(await violations(file, imp(from))).toEqual([])
  })
})
