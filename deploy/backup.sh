#!/usr/bin/env bash
# Guildhall 資料庫備份：用 pg_dump 匯出到指定目錄，檔名帶日期與時間，刪掉超過 N 天的舊檔。
#
#   deploy/backup.sh --dir /mnt/backup/guildhall [--keep-days 14] [--container guildhall-db] [--engine podman|docker]
#                    [--data-path <PostgreSQL 資料所在的路徑>] [--allow-same-disk] [--require-mount]
#
# 每次產生兩個檔案：guildhall-<日期>_<時間>.dump（pg_dump 的自訂格式）與同名加 .json 的記錄
# （匯出當下的文件數、版本數、分享數、原始檔總位元組數、最新的遷移編號與 sha256），還原演練（restore-drill.sh）靠它比對。
# 一份匯出涵蓋全部資料，包括原始檔（versions.raw）；設定檔與金鑰不在裡面，另外保管。
#
# 保證：
#   - 失敗以非 0 結束，不留下半份當成功：先寫成暫存檔，匯出完整、pg_restore 讀得回來、記錄寫好，才換成正式檔名；
#   - 失敗時不刪任何舊檔：刪舊檔只在這一次完整成功之後；
#   - 備份目錄和 PostgreSQL 資料在同一個檔案系統上就拒絕（同一顆硬碟壞了，資料和備份一起沒）；--allow-same-disk 明寫才放行。
#     比對的是檔案系統（stat 的裝置編號）：同一顆硬碟的不同分割區是不同的檔案系統，會被放行，所以要自己確認備份目錄是另一顆「實體」硬碟。
#
# 資料庫容器要設了 POSTGRES_USER 與 POSTGRES_DB 環境變數（deploy/compose.yaml 已設），腳本用它們連資料庫。
# 需要 bash、jq、coreutils（date、find、stat、sha256sum、mktemp），以及 podman 或 docker。
# 要能執行 podman／docker 與讀取資料 volume 的路徑（用 docker 時多半要 root）。
set -euo pipefail

ENGINE="${GUILDHALL_ENGINE:-}"
CONTAINER="${GUILDHALL_DB_CONTAINER:-guildhall-db}"
KEEP_DAYS=14
DIR=""
DATA_PATH=""
ALLOW_SAME_DISK=0
REQUIRE_MOUNT=0

die() { echo "backup：$*" >&2; exit 1; }
usage() { sed -n '2,/^set -euo/p' "$0" | sed '$d' | sed 's/^# \{0,1\}//'; }

while [ $# -gt 0 ]; do
  case "$1" in
    --dir) [ $# -ge 2 ] || die "--dir 需要一個目錄"; DIR="$2"; shift 2 ;;
    --keep-days) [ $# -ge 2 ] || die "--keep-days 需要一個天數"; KEEP_DAYS="$2"; shift 2 ;;
    --container) [ $# -ge 2 ] || die "--container 需要一個容器名稱"; CONTAINER="$2"; shift 2 ;;
    --engine) [ $# -ge 2 ] || die "--engine 需要 podman 或 docker"; ENGINE="$2"; shift 2 ;;
    --data-path) [ $# -ge 2 ] || die "--data-path 需要一個路徑"; DATA_PATH="$2"; shift 2 ;;
    --allow-same-disk) ALLOW_SAME_DISK=1; shift ;;
    --require-mount) REQUIRE_MOUNT=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) die "不認得的參數 $1（--help 看用法）" ;;
  esac
done

[ -n "$DIR" ] || die "必須用 --dir 指定備份目錄（例如另一顆硬碟的掛載點 /mnt/backup/guildhall）"
[[ "$KEEP_DAYS" =~ ^[1-9][0-9]*$ ]] || die "--keep-days 要是正整數，實際為 '$KEEP_DAYS'"
if [ -z "$ENGINE" ]; then
  if command -v podman >/dev/null 2>&1; then ENGINE=podman; elif command -v docker >/dev/null 2>&1; then ENGINE=docker; else die "找不到 podman 或 docker（可用 --engine 指定）"; fi
fi
command -v jq >/dev/null 2>&1 || die "需要 jq"
[ -d "$DIR" ] || die "備份目錄 $DIR 不存在：不替你建立，免得硬碟沒掛上時寫進主機的系統碟"
[ -w "$DIR" ] || die "備份目錄 $DIR 不能寫入"
if [ "$REQUIRE_MOUNT" = 1 ]; then
  mountpoint -q "$DIR" || die "--require-mount：$DIR 不是掛載點，備份硬碟可能沒有掛上"
fi

# ---- 備份目錄不能和 PostgreSQL 資料在同一個檔案系統 ----
if [ -z "$DATA_PATH" ]; then
  DATA_PATH="$("$ENGINE" inspect "$CONTAINER" --format '{{range .Mounts}}{{if eq .Destination "/var/lib/postgresql/data"}}{{.Source}}{{end}}{{end}}' 2>/dev/null || true)"
fi
if [ "$ALLOW_SAME_DISK" = 0 ]; then
  [ -n "$DATA_PATH" ] || die "找不到容器 $CONTAINER 的資料目錄，無法確認備份目錄在另一顆硬碟上；用 --data-path 指定資料所在的路徑，或確定要這樣做就加 --allow-same-disk（也請確認容器名稱 --container 正確）"
  data_dev="$(stat -c %d -- "$DATA_PATH" 2>/dev/null)" || die "讀不到資料目錄 $DATA_PATH（權限不足？docker 的 volume 通常要 root）；用 --data-path 指定可讀的路徑，或加 --allow-same-disk"
  backup_dev="$(stat -c %d -- "$DIR")"
  if [ "$data_dev" = "$backup_dev" ]; then
    die "備份目錄 $DIR 和 PostgreSQL 資料（$DATA_PATH）在同一個檔案系統上，拒絕備份：同一顆硬碟壞了，資料和備份會一起沒。改用另一顆硬碟的掛載點；確定要這樣做才加 --allow-same-disk"
  fi
fi

# ---- 匯出 ----
STAMP="$(date +%Y-%m-%d_%H%M%S)"
FINAL="$DIR/guildhall-$STAMP.dump"
[ ! -e "$FINAL" ] || die "$FINAL 已經存在，不覆蓋"
TMP="$(mktemp "$DIR/.guildhall-backup.XXXXXX")"
TMP_JSON="$TMP.json"
cleanup() { rm -f -- "$TMP" "$TMP_JSON"; }
trap cleanup EXIT # 任何一步失敗，暫存檔都會被收掉，正式檔名不會出現

COUNTS_SQL="select json_build_object('documents',(select count(*) from documents),'versions',(select count(*) from versions),'sharings',(select count(*) from sharings),'raw_bytes',(select coalesce(sum(length(raw)),0) from versions),'migrations',(select coalesce(max(version),0) from schema_migrations))"
counts() {
  "$ENGINE" exec "$CONTAINER" sh -c "psql -U \"\$POSTGRES_USER\" -d \"\$POSTGRES_DB\" -Atq -c \"$COUNTS_SQL\"" | jq -cS -e '.' \
    || die "查不到文件數（容器 $CONTAINER 沒在跑、名稱不對，或資料庫還沒有遷移過）"
}

# 文件、版本與分享只會新增、不會刪除：匯出前後的筆數相同，就表示匯出的內容正是這個筆數。
# 匯出的當下有人上傳而不一致時重來，最多三次。
"$ENGINE" exec "$CONTAINER" sh -c '[ -n "$POSTGRES_USER" ] && [ -n "$POSTGRES_DB" ]' \
  || die "容器 $CONTAINER 沒在跑、名稱不對（--container），或沒有設 POSTGRES_USER 與 POSTGRES_DB 環境變數"
attempt=0
while :; do
  attempt=$((attempt + 1))
  before="$(counts)"
  "$ENGINE" exec "$CONTAINER" sh -c 'pg_dump -U "$POSTGRES_USER" -Fc "$POSTGRES_DB"' > "$TMP" \
    || die "pg_dump 失敗，沒有留下備份"
  after="$(counts)"
  [ "$before" = "$after" ] && break
  [ "$attempt" -lt 3 ] || die "匯出期間資料一直在變（前 $before、後 $after），無法記下一致的筆數；稍後再試"
  echo "backup：匯出期間有人寫入，重來（第 $attempt 次）" >&2
done
bytes="$(stat -c %s -- "$TMP")"
[ "$bytes" -gt 0 ] || die "匯出的檔案是空的"
"$ENGINE" exec -i "$CONTAINER" pg_restore --list < "$TMP" > /dev/null || die "匯出的檔案 pg_restore 讀不回來，沒有留下備份"
sha="$(sha256sum -- "$TMP" | cut -d' ' -f1)"
jq -n --arg file "$(basename "$FINAL")" --arg created "$(date -Iseconds)" --arg sha "$sha" --argjson bytes "$bytes" --argjson counts "$after" \
  '{file:$file,created:$created,sha256:$sha,bytes:$bytes,counts:$counts}' > "$TMP_JSON" || die "寫不出記錄檔"
mv -- "$TMP_JSON" "$FINAL.json"
mv -- "$TMP" "$FINAL" # 最後才換成正式檔名：看得到正式檔名，就表示上面每一步都成功了
trap - EXIT

# ---- 只在完整成功之後才刪舊檔 ----
find "$DIR" -maxdepth 1 -type f \( -name 'guildhall-*.dump' -o -name 'guildhall-*.dump.json' \) -mtime "+$KEEP_DAYS" -delete
find "$DIR" -maxdepth 1 -type f -name '.guildhall-backup.*' -mtime +1 -delete # 以前被殺掉的行程留下的暫存檔

echo "備份完成：$FINAL（$bytes 位元組；$(jq -r '"文件 \(.documents)、版本 \(.versions)、分享 \(.sharings)"' <<< "$after")；保留 $KEEP_DAYS 天）"
