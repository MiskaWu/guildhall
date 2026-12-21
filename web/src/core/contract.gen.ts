// 由 scripts/gen-contract.mjs 從 api/openapi.yaml 產生，請勿手改（在 web 目錄執行 corepack pnpm run gen:api）。
export const contract = {
  "fileMaxBytes": 8388608,
  "capture": {
    "titleMax": 200,
    "authorMax": 200,
    "channelMax": 200,
    "sharedByMax": 200,
    "urlMax": 2000,
    "urlPattern": "^https?://"
  },
  "searchQueryMax": 200
} as const
