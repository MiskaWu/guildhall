# 開發與驗收

- 先閱讀 README.md、docs/status.md、docs/ADR-001.md 和 docs/acceptance.md。
- 只改自己工作負責的目錄（見 docs/status.md）。介面、API 契約、CI 與驗收主程式由負責人持有，要改先回報。
- 使用合成資料。只依明確授權的來源範圍收錄。禁止把原始資料、憑證或 .local 提交進版控。repo 內不放任何組織的名稱、網址或帳號，品牌走設定檔。
- 保持領域邏輯與外部服務、UI 分離。web/src/core 不得依賴 React、Vue 或元件庫。
- 改動同步與授權時，先寫下預期可見性和錯誤行為。避免在模型中呼叫受測實作。若行為規格改變，列明新舊差異及驗收影響。
- 從專案根目錄執行 node tools/verify.mjs，綠了才 commit。新增的檢查放在 tools/checks/<名稱>.mjs，驗收主程式會自動執行。回報指令、結束碼、反例與未驗項目。禁止只依 AI 自評、單案重播或舊紀錄判定通過。
