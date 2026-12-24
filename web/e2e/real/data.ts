// 真伺服器模式的資料依賴：deploy/dev/seed/events.json 的四份合成文件（記憶體儲存，每次啟動都是同一份）。
// 帳號與群組見 web/e2e/README.md：alice＝企劃組、bob＝美術組、dave＝管理者。
import world from './world.json' with {type: 'json'}

export const brand = world

export const seed = {
  rules: {
    id: 'seed-upgrade-rules',
    title: '角色升星規則（合成範例）',
    keyword: '升星',
    v1: {text: '三枚星塵', query: '三枚星塵', sharedBy: '示範使用者甲', channel: '玩法設計', sharedOn: '2026-11-18', source: 'discord', sourceLabel: 'Discord'},
    v2: {text: '兩枚星塵', query: '兩枚星塵', sharedBy: '示範使用者乙', channel: '企劃資料夾', sharedOn: '2026-12-02', source: 'drive', sourceLabel: '雲端硬碟'},
    latest: 2,
    /** 群組在畫面上的顯示名稱（由 run.mjs 寫進部署設定）；上傳與篩選送的是 id，畫面一律選名稱。 */
    group: '企劃組',
  },
  palette: {id: 'seed-palette', title: '角色配色參考（合成範例）', keyword: '配色'},
  handbook: {id: 'seed-handbook', title: '新人手冊（合成範例）'},
}

export const upload = {
  file: {name: 'e2e-new-version.md', text: '# 角色升星規則（e2e 上傳）\n\n這一版需要一枚星塵。\n'},
  marker: '一枚星塵',
  source: '雲端硬碟',
  channel: 'e2e',
}

/** 登入狀態檔由 tools/checks/web.mjs 的真伺服器步驟事先存好，放在 E2E_STATE_DIR。 */
export function stateFor(user: 'alice' | 'bob' | 'dave' | 'alice-logout' | `tracker-${TrackerUser}`): string {
  const dir = process.env.E2E_STATE_DIR
  if (!dir) throw new Error('真伺服器的測試需要 E2E_STATE_DIR（見 e2e/README.md）')
  return `${dir}/${user}.json`
}

/** 工單的測試另有一台伺服器：儲存是空的 PostgreSQL，四個帳號都能用工單。 */
export type TrackerUser = 'alice' | 'bob' | 'carol' | 'dave'
export const trackerUrl = process.env.E2E_TRACKER_URL ?? ''

export const idpUrl = process.env.E2E_IDP_URL ?? ''
