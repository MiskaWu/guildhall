# web

React、Vite、TypeScript 的前端。分層與依賴方向見 `docs/ADR-001.md`，由 ESLint 的 `no-restricted-imports` 把關。

```bash
cd web
corepack pnpm install
corepack pnpm dev
```

- 資料來源由環境變數 `VITE_API_MODE` 選：`fake`（記憶體內的假資料）或 `real`。沒設時，`dev` 用 `fake`、`build` 用 `real`。
- 接真後端：`VITE_API_MODE=real GUILDHALL_API=http://localhost:8080 corepack pnpm dev`，dev server 會把 `/api` 與 `/auth` 轉過去。
- 型別由 `../api/openapi.yaml` 產生到 `src/api/schema.gen.ts`（進版控）；契約改了就跑 `corepack pnpm run gen:api`，檢查會比對兩者是否一致。
- pnpm 一律在 `web` 目錄裡經 corepack 呼叫：版本與雜湊鎖在 `package.json` 的 `packageManager`，corepack 只在這個目錄裡讀得到它。
- 檢查：`lint`、`typecheck`、`test`、`build`；整套由 `tools/checks/web.mjs` 在 `node tools/verify.mjs` 裡執行。
- `src/core/target.test.mts` 用 Node 內建測試跑（`node --test`），Vitest 不收它。
