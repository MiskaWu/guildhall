# 用可重播的反例驗收同步行為

## 驗收契約

MBT（Model-Based Testing）讓測試從模型與事件產生大量操作。這裡由 [測試模型](../internal/knowledge/model_test.go) 回頭檢視完整事件歷史，推導此刻應有的狀態、版本與可見性。[應用程式](../internal/knowledge/catalog.go) 則逐步更新資料。兩邊使用不同算法，測試每一步都比對實際搜尋、最新版、固定版、越界版與寫入拒絕結果。

| 代碼 | 事件 | 預期 |
|---|---|---|
| G | 明確授權 | 可收錄，恢復舊版的政策待組織確認 |
| R | 撤銷 | 所有版本與標題均不可見 |
| A、B | 兩份不同的同步內容 | 只接受有效授權，與上一版相同則不增版 |
| M | 來源失效 | 保留最後成功副本，標記過期 |
| L | 無效或過期授權的回傳 | 拒絕寫入，保留原狀 |

枚舉長度 1 至 6 的所有非空序列，共 55,986 條，先短後長。反例能定位到此字母表中最短失敗長度。這項測試只涵蓋單一文件、單一操作者、循序事件及兩份內容。沒有證明無限步驟、多文件權限、並行排程、分散式儲存或程式本身完全正確。相同授權期間的並行工作亂序尚未處理。

## AI 怎麼參與

1. 人先審閱上述規則，尤其是失聯、撤權與重新授權的差別。AI 可以提出模稜兩可的反例。
2. AI 修改實作後跑 `node tools/verify.mjs`。保留失敗歷史、第一次偏離的觀測值、原始退出碼。不得只跑局部重播就宣告完成。
3. 以最短失敗序列重現問題，修正實作再跑全套。需求變更要另外記錄模型的改動，避免讓兩邊同時接受同一個錯誤。
4. 當成功標準包含畫面，將同一組事件轉為可觀察的 Playwright 操作。用角色、名稱和實際內容驗收，另用真人確認中文輸入法、簡報字型及試算表圖表。

PowerShell 單案重播範例

```powershell
$env:GUILDHALL_TRACE = 'GARGL'
try { go test -count=1 -run TestModel -v ./internal/knowledge }
finally { Remove-Item Env:GUILDHALL_TRACE -ErrorAction SilentlyContinue }
```

GARGL 表示收錄 A 後撤權，再授權時收到舊同步。預期舊工作被拒絕，歷史仍是 A。完整驗收會用 Go overlay 在暫存區故意移除讀取撤權檢查和同步授權代次檢查，確認兩種錯誤都能觸發反例、能重播，且正常程式能通過原序列。若突變位置因重構改變，需重選對應保護，不可跳過。

## 何時換工具

現階段直接用 Go 標準測試即可。互動圖複雜後，[XState Graph](https://stately.ai/docs/xstate/v5/graph) 可由圖產生前端測試路徑。[fast-check](https://fast-check.dev/docs/guides/model-based-testing/) 可探索不同資料與更長的命令序列並縮小反例。若要研究兩個 worker 在撤權、重試與寫入之間的所有交錯，再評估 TLA+ 與 TLC 對有限模型進行 model checking。形式模型結論仍需搭配實作測試。
