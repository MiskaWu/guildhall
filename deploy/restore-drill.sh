#!/usr/bin/env bash
# 還原演練：把一份備份還原到另一個一次性的 PostgreSQL，用指定的 Guildhall 映像連上去，驗：
#   一、備份檔的 sha256 與匯出時記下的相同（沒有在搬運或存放的過程中壞掉）；
#   二、還原成功，文件數、版本數、分享數、原始檔總位元組數、遷移編號都和匯出時記下的一樣；
#   三、Guildhall 連上還原的資料庫起得來（遷移通過、/healthz 回 ok），起來之後筆數仍然相同，紀錄裡沒有錯誤。
# 全程只碰一次性的容器與網路，不碰正式的資料庫與容器；結束（含失敗、Ctrl-C）時全部移除。任何一項不符就以非 0 結束。
#
#   deploy/restore-drill.sh --image registry.example.invalid/guildhall:v0.2.0 /mnt/backup/guildhall/guildhall-2026-12-21_030000.dump
#                           [--pg-image <PostgreSQL 映像>] [--engine podman|docker] [--expect-version v0.2.0]
#
# 備份旁邊要有同名加 .json 的記錄（backup.sh 一起產生）。需要 bash、jq、curl，以及 podman 或 docker。
set -euo pipefail

ENGINE="${GUILDHALL_ENGINE:-}"
PG_IMAGE="${GUILDHALL_PG_IMAGE:-docker.io/library/postgres:17.12@sha256:2c8b5bd9fc09bfde001dd6a6f7cd19294a20be098d555b64c945a1de8a233a49}"
IMAGE=""
EXPECT_VERSION=""
DUMP=""

die() { echo "restore-drill：$*" >&2; exit 1; }
usage() { sed -n '2,/^set -euo/p' "$0" | sed '$d' | sed 's/^# \{0,1\}//'; }

while [ $# -gt 0 ]; do
  case "$1" in
    --image) [ $# -ge 2 ] || die "--image 需要一個映像"; IMAGE="$2"; shift 2 ;;
    --pg-image) [ $# -ge 2 ] || die "--pg-image 需要一個映像"; PG_IMAGE="$2"; shift 2 ;;
    --engine) [ $# -ge 2 ] || die "--engine 需要 podman 或 docker"; ENGINE="$2"; shift 2 ;;
    --expect-version) [ $# -ge 2 ] || die "--expect-version 需要一個版本"; EXPECT_VERSION="$2"; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    -*) die "不認得的參數 $1（--help 看用法）" ;;
    *) [ -z "$DUMP" ] || die "只能指定一份備份"; DUMP="$1"; shift ;;
  esac
done

[ -n "$IMAGE" ] || die "必須用 --image 指定要驗的 Guildhall 映像（新版的 tag）"
[ -n "$DUMP" ] || die "必須指定一份備份檔"
[ -s "$DUMP" ] || die "備份檔 $DUMP 不存在或是空的"
META="$DUMP.json"
[ -s "$META" ] || die "找不到匯出時的記錄 $META（backup.sh 會一起產生）；沒有它無法比對筆數"
if [ -z "$ENGINE" ]; then
  if command -v podman >/dev/null 2>&1; then ENGINE=podman; elif command -v docker >/dev/null 2>&1; then ENGINE=docker; else die "找不到 podman 或 docker（可用 --engine 指定）"; fi
fi
command -v jq >/dev/null 2>&1 || die "需要 jq"
command -v curl >/dev/null 2>&1 || die "需要 curl"

t0=$SECONDS
SUFFIX="$$-$RANDOM"
NET="guildhall-drill-$SUFFIX"
DB="guildhall-drill-db-$SUFFIX"
APP="guildhall-drill-app-$SUFFIX"
WORK="$(mktemp -d)"
cleanup() {
  "$ENGINE" rm -f -t 0 "$APP" "$DB" >/dev/null 2>&1 || true
  "$ENGINE" network rm "$NET" >/dev/null 2>&1 || true
  rm -rf -- "$WORK"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# ---- 一、備份檔沒有壞 ----
expected_sha="$(jq -er '.sha256' "$META")" || die "記錄檔 $META 讀不出 sha256"
actual_sha="$(sha256sum -- "$DUMP" | cut -d' ' -f1)"
[ "$expected_sha" = "$actual_sha" ] || die "備份檔的 sha256 和匯出時記下的不同（記下 $expected_sha、實際 $actual_sha）：檔案在搬運或存放時壞了，不要拿它還原"
want="$(jq -cS -e '.counts' "$META")" || die "記錄檔 $META 沒有 counts"

# ---- 二、還原到一次性的 PostgreSQL ----
PGPASS="$(head -c 18 /dev/urandom | base64 | tr -d '/+=')"
"$ENGINE" network create "$NET" >/dev/null || die "建不了一次性的網路"
"$ENGINE" run -d --rm --name "$DB" --network "$NET" -e "POSTGRES_PASSWORD=$PGPASS" --tmpfs /var/lib/postgresql/data \
  "$PG_IMAGE" -c fsync=off >/dev/null || die "起不了一次性的 PostgreSQL（映像 $PG_IMAGE）"
for _ in $(seq 1 120); do
  # -h 127.0.0.1：初始化階段的暫時伺服器只聽 unix socket，這樣問到的才是真正的伺服器
  "$ENGINE" exec "$DB" pg_isready -h 127.0.0.1 -U postgres -q && break
  sleep 0.5
done
"$ENGINE" exec "$DB" pg_isready -h 127.0.0.1 -U postgres -q || die "一次性的 PostgreSQL 60 秒內沒有就緒"
"$ENGINE" exec -i "$DB" pg_restore -U postgres -d postgres --no-owner --exit-on-error < "$DUMP" || die "pg_restore 失敗"

COUNTS_SQL="select json_build_object('documents',(select count(*) from documents),'versions',(select count(*) from versions),'sharings',(select count(*) from sharings),'raw_bytes',(select coalesce(sum(length(raw)),0) from versions),'migrations',(select coalesce(max(version),0) from schema_migrations))"
restored_counts() {
  "$ENGINE" exec "$DB" psql -U postgres -d postgres -Atq -c "$COUNTS_SQL" | jq -cS -e '.'
}
got="$(restored_counts)" || die "還原後查不到筆數（備份的內容不對？）"
[ "$got" = "$want" ] || die "還原後的筆數和匯出時記下的不同：匯出時 $want、還原後 $got"

# ---- 三、新版的 Guildhall 連上還原的資料庫 ----
chmod 755 "$WORK"
head -c 32 /dev/urandom | base64 > "$WORK/session_key"
head -c 18 /dev/urandom | base64 | tr -d '/+=' > "$WORK/client_secret"
printf '%s\n' "$PGPASS" > "$WORK/db_password"
cat > "$WORK/config.yaml" <<YAML
listen: 0.0.0.0:8080
public_url: http://127.0.0.1:8080
web_dir: /app/web
storage: postgres
database:
  url: postgres://postgres@$DB:5432/postgres?sslmode=disable
  password_file: /run/secrets/db_password
admin_groups: [drill/admins]
branding: {name: 還原演練}
auth:
  issuer: http://127.0.0.1:9 # 演練不登入；提供者連不上，服務照常起來
  client_id: drill
  client_secret_file: /run/secrets/client_secret
  session_key_file: /run/secrets/session_key
  groups_claim: groups
YAML
chmod 644 "$WORK/config.yaml" "$WORK/session_key" "$WORK/client_secret" "$WORK/db_password" # 一次性的假值，容器裡的非 root 使用者要讀得到
"$ENGINE" run -d --rm --name "$APP" --network "$NET" -p 127.0.0.1::8080 \
  -v "$WORK/config.yaml:/etc/guildhall/config.yaml:ro" -v "$WORK/session_key:/run/secrets/session_key:ro" -v "$WORK/client_secret:/run/secrets/client_secret:ro" -v "$WORK/db_password:/run/secrets/db_password:ro" \
  "$IMAGE" >/dev/null || die "起不了 Guildhall 容器（映像 $IMAGE）"
port="$("$ENGINE" port "$APP" 8080/tcp | head -n1)"
port="${port##*:}"
[[ "$port" =~ ^[0-9]+$ ]] || die "讀不到 Guildhall 對外的埠"
health=""
for _ in $(seq 1 120); do
  health="$(curl -fsS --max-time 3 "http://127.0.0.1:$port/healthz" 2>/dev/null || true)"
  [ -n "$health" ] && break
  sleep 0.5
done
[ -n "$health" ] || die "Guildhall 60 秒內沒有起來（連得上還原的資料庫嗎？遷移失敗？）：$("$ENGINE" logs "$APP" 2>&1 | tail -n 5)"
[ "$(jq -r '.status' <<< "$health")" = "ok" ] || die "/healthz 不是 ok：$health"
version="$(jq -r '.version' <<< "$health")"
if [ -n "$EXPECT_VERSION" ] && [ "$version" != "$EXPECT_VERSION" ]; then
  die "/healthz 的版本是 $version，不是預期的 $EXPECT_VERSION"
fi
after="$(restored_counts)" || die "伺服器起來之後查不到筆數"
[ "$after" = "$want" ] || die "伺服器連上之後筆數變了：原本 $want、現在 $after"
if "$ENGINE" logs "$APP" 2>&1 | grep -q 'level=ERROR'; then
  die "Guildhall 的紀錄有錯誤：$("$ENGINE" logs "$APP" 2>&1 | grep 'level=ERROR' | head -n 3)"
fi

echo "還原演練通過（$((SECONDS - t0)) 秒）：$(basename "$DUMP")，版本 $version，$(jq -r '"文件 \(.documents)、版本 \(.versions)、分享 \(.sharings)、原始檔 \(.raw_bytes) 位元組"' <<< "$want")，與匯出時記下的相同"
