// 假資料模式的資料依賴（真伺服器的在 ../real/data.ts）。
// 假資料模式（預設）：這些值對應 src/api/fake.ts 的固定回應。
// 真伺服器模式（E2E_BASE_URL）：種子資料要照這份建立——testdata/ 的情境，
// 小明 2026-11-18 在 Discord #玩法設計分享第 1 版（8 枚），小芳 2026-12-02 在 NAS 放第 2 版（12 枚），
// 同一份文件、同一個群組；測試帳號屬於該群組。
export const seed = {
  doc: {id: 'hero', title: '角色升星設計', author: '企劃甲', latest: 2},
  v1: {text: '8 枚碎片', query: '8 枚', sharedBy: '小明', source: 'Discord', channel: '玩法設計', sharedOn: '2026-11-18'},
  v2: {text: '12 枚碎片', query: '12 枚', sharedBy: '小芳', source: 'NAS', channel: '企劃目錄', sharedOn: '2026-12-02'},
  keyword: '升星',
  group: '企劃組',
}

// 收錄頁要送出的內容（不依賴既有資料，真伺服器上會多一份新文件）。
export const upload = {
  file: {name: 'e2e-upload.md', mimeType: 'text/markdown', text: '# e2e\n\n這是自動測試上傳的檔案。\n'},
  source: 'NAS',
  channel: 'e2e',
}
