# 資料庫遷移的規範

遷移是 `NNNN_名稱.sql`，由 `store.Migrate` 在服務啟動時依編號套用，並記進 `schema_migrations`。
目標：新版跑過遷移之後，**舊的執行檔（舊 tag）還能照常啟動**，出事時才退得回去；
只有真的做不到時，才用宣告把它標出來。

## 每個遷移的檔頭

檔案最前面的註解行宣告自己的性質。第 2 號起一定要有 `breaking`，缺了或寫錯，`store.Migrate`
連資料庫都不碰就拒絕：

```sql
-- breaking: no
-- transaction: yes
```

| 宣告 | 值 | 意思 |
|---|---|---|
| `breaking` | `no` | 舊版執行檔在這個遷移之後仍能正確讀寫。 |
| | `yes` | 舊版執行檔在這個遷移之後會出錯，或會把資料寫壞。 |
| `transaction` | `yes`（預設） | 整個檔案和它的紀錄在同一個交易裡，失敗就整個退回。 |
| | `no` | 不包交易：整個檔案當一個語句執行，成功後才記錄。 |

第 1 號沒有宣告，記為 `breaking`（沒說就當會破壞）。已套用過的檔案不能改，改了會被拒絕：要改就加新檔。

## 舊版遇到不認得的遷移

套用時，`breaking` 會連同編號、名稱、檔案雜湊記進 `schema_migrations`。舊版啟動時，
資料庫裡有它不認得的遷移：

- 標成 `breaking: no`：只在日誌寫一行警告，照常啟動。
- 標成 `breaking: yes`：拒絕啟動，訊息會指出是哪個遷移。

這條規則從有 `breaking` 欄位的版本開始生效。更早的執行檔不認得 `schema_migrations.breaking`，
遇到任何不認得的遷移都會拒絕；要能退回的目標版本，必須是這條規則之後的版本。

## 什麼算「不會破壞」

舊版執行檔完全不知道這個遷移存在，還要能正確運作。所以：

- 加欄位：要可為 NULL 或有預設值（`NOT NULL DEFAULT ''`）。舊版的 INSERT 沒有列這個欄位。
- 加表、加索引：舊版不用它，不受影響。
- 產生欄位（`GENERATED ALWAYS AS … STORED`）：舊版不寫它，資料庫替它算。
- 舊版重寫整列時會把新欄位重設成預設值。這是「舊版不認得的資料」，不是它寫壞的資料，
  但要在遷移的註解寫明，讓退回時知道會掉什麼（見 `0002_recorded_by.sql`）。

下列都算會破壞，要標 `breaking: yes`，並且先分兩步走（新版先能讀寫新舊兩種形狀，下一個版本再拆舊的）：

- 刪欄位、刪表、改欄位名稱或型別。
- 加 `NOT NULL` 而沒有預設值，或加舊資料不一定滿足的 CHECK／唯一限制。
- 改變既有欄位的含意（舊版讀到會誤判）。

## 鎖與耗時

- `ALTER TABLE … ADD COLUMN … STORED`、改型別、`VALIDATE CONSTRAINT` 這類會改寫整張表或掃全表的，
  要在遷移註解寫明它會鎖住哪張表、大概多久，讓人挑安靜的時段。
- 遷移不受連線池的語句逾時（預設 5 秒）管，也不受等鎖的限制；跑多久都不會被切斷。
- 同時啟動的多個執行個體會排隊：其餘的等拿到鎖，再看到已經套用而什麼都不做。

## 建大表的索引：不包交易

`CREATE INDEX CONCURRENTLY` 不能在交易裡。宣告 `-- transaction: no`，並遵守：

1. **整個檔案只有一個語句。** 多個語句會被當成一個隱含交易，PostgreSQL 會拒絕。
2. **能重跑。** 語句成功後才記錄，中途被打斷（程序被殺、連線斷）會在下次啟動時再跑一次，
   所以要寫 `IF NOT EXISTS`。
3. **被打斷會留下失效的索引。** `IF NOT EXISTS` 看到名字就跳過，失效的索引會被當成已經建好。
   重跑前先查再刪：

   ```sql
   SELECT c.relname FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid WHERE NOT i.indisvalid;
   DROP INDEX CONCURRENTLY <名稱>;
   ```

範例見 `0005_search_text_index.sql`。

同時啟動的多個執行個體不會互相卡死：取遷移鎖用輪詢（`pg_try_advisory_lock`），
不在一個語句裡等。`CREATE INDEX CONCURRENTLY` 會等所有比它早開始的語句結束，
若有實例正卡在「等鎖」的語句裡，兩邊會互等成死結；`TestMigrateConcurrently` 守著這一點。

## 寫之前

- 資料庫編碼必須是 UTF8（搜尋欄位的正規化依賴它；`0003` 會檢查）。
- `0004` 會建 `pg_trgm` 擴充：資料庫上有 CREATE 權限就會自己建；沒有的話，請 DBA 先在該資料庫執行 `CREATE EXTENSION pg_trgm`。
  程式從 `0008` 起已不再用它（搜尋改用每個版本寫入時算好的指紋，`internal/store/signature.go`；`0008` 也把 `0005` 的索引拿掉），
  留著只因為已套用的遷移不能改。
- 測試：`internal/store/migrate_test.go` 用 `store.MigrateFS` 扮演舊版與新版。新增遷移後，
  加一個測試證明舊版（只認得前面的遷移）在這個資料庫上的行為與宣告一致。
