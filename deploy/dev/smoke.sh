#!/usr/bin/env bash
# 對跑在本機的 server 與測試版 Casdoor 走完整的一遍，每一步都檢查，任何一步不符就以非零結束：
#   一、登入、登出（使用者可用參數指定，預設 alice）：登入前 401、登入、/api/me 帶出群組、跨站登出被擋、登出、再 401。
#   二、知識庫的故事：alice（企劃組）上傳一份企劃文件；bob（美術組）搜不到、開啟得 404，
#       他對這份看不到的文件補傳也得 404 且什麼都沒改；非管理者撤下得 403；
#       dave（管理者）撤下；之後連 alice 也看不到、也不能再補傳。
# 瀏覽器在 Casdoor 登入頁做的事是呼叫它的 /api/login，這裡直接呼叫同一支。
# 用法：deploy/dev/smoke.sh [使用者名稱，預設 alice]
# 後端若用 server.dev-vite.yaml 啟動（public_url 是 :5173），要告訴它：
#   ORIGIN=http://localhost:5173 deploy/dev/smoke.sh bob
# 後端用記憶體儲存，重啟就清空；故事每次用一個新的比對字串，重跑不會互相干擾。
set -euo pipefail

APP="${APP_URL:-http://localhost:8080}"
IDP="${IDP_URL:-http://localhost:8000}"
ORIGIN="${ORIGIN:-$APP}" # 改狀態請求要帶的 Origin，必須等於後端設定的 public_url
USER_NAME="${1:-alice}"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

say() { printf '%s\n' "$*"; }
FAILS=0
# check <說明> <預期> <實際>
check() {
  if [ "$2" = "$3" ]; then say "  ok  $1 → $3"; else say "  不符 $1 → $3（應為 $2）"; FAILS=$((FAILS + 1)); fi
}
# req <使用者> <方法> <路徑> [curl 參數…]：回傳狀態碼，回應本文放在 $WORK/body
req() {
  local who="$1" method="$2" path="$3"
  shift 3
  local origin=()
  # 改狀態的請求預設帶正確的 Origin；呼叫端自己帶了 Origin（測跨站）就不再加。
  if [ "$method" != GET ] && [[ " $* " != *" Origin: "* ]]; then origin=(-H "Origin: $ORIGIN"); fi
  curl -s -o "$WORK/body" -w '%{http_code}' -X "$method" "${origin[@]}" -b "$WORK/$who.jar" -c "$WORK/$who.jar" "$@" "$APP$path"
}

# 登入：從應用程式開始，在 Casdoor 換到授權碼，再回到應用程式。成功時回傳 /auth/callback 的狀態碼。
login() {
  local who="$1" jar="$WORK/$1.jar" loc state resp code
  loc="$(curl -s -o /dev/null -w '%{redirect_url}' -b "$jar" -c "$jar" "$APP/auth/login?next=/search")"
  qp() { printf '%s' "$loc" | tr '?&' '\n\n' | grep "^$1=" | head -1 | cut -d= -f2-; }
  state="$(qp state)"
  resp="$(curl -s -X POST -H 'Content-Type: application/json' \
    -d "{\"application\":\"guildhall-dev\",\"organization\":\"dev-org\",\"username\":\"${who}\",\"password\":\"dev-password\",\"type\":\"code\",\"autoSignin\":false}" \
    "$IDP/api/login?clientId=$(qp client_id)&responseType=code&redirectUri=$(qp redirect_uri)&type=code&scope=$(qp scope)&state=${state}&nonce=$(qp nonce)&code_challenge_method=S256&code_challenge=$(qp code_challenge)")"
  code="$(printf '%s' "$resp" | jq -er 'select(.status=="ok") | .data')" || { say "Casdoor 登入失敗（$who）: $resp"; exit 1; }
  curl -s -o /dev/null -w '%{http_code}' -b "$jar" -c "$jar" "$APP/auth/callback?code=${code}&state=${state}"
}

say "一、登入與登出（$USER_NAME）"
check "登入前 /api/me" 401 "$(req "$USER_NAME" GET /api/me)"
check "回呼" 302 "$(login "$USER_NAME")"
check "登入後 /api/me" 200 "$(req "$USER_NAME" GET /api/me)"
say "      $(jq -c . "$WORK/body")"
check "群組帶 id 與顯示名稱" "true" "$(jq '.groups | all(.id and .name)' "$WORK/body")"
check "跨站登出（Origin 不對）" 403 "$(req "$USER_NAME" POST /auth/logout -H 'Origin: https://evil.example')"
check "登出" 204 "$(req "$USER_NAME" POST /auth/logout)"
check "登出後 /api/me" 401 "$(req "$USER_NAME" GET /api/me)"

say "二、知識庫的故事"
MARK="smoke$(date +%s)$$" # 只有這次上傳的文件含有它；搜尋用它，種子資料不會混進來
printf '# 煙霧測試用企劃文件\n\n%s 是這次測試獨有的字。\n' "$MARK" >"$WORK/doc.md"
for u in alice bob dave; do check "$u 登入" 302 "$(login "$u")"; done
search_count() { req "$1" GET "/api/search?q=$MARK" >/dev/null && jq '.results | length' "$WORK/body"; }

upload() { # <使用者> <群組> [doc 編號] [來源，預設 other]
  local doc=()
  [ -n "${3:-}" ] && doc=(--form-string "doc=$3")
  req "$1" POST /api/captures -F "file=@$WORK/doc.md;filename=${MARK}.md" --form-string "group=dev-org/$2" \
    --form-string "source=${4:-other}" --form-string channel=煙霧測試 --form-string "sharedOn=$(date +%F)" "${doc[@]}"
}

check "alice 上傳企劃文件" 201 "$(upload alice planning)"
DOC="$(jq -er .doc "$WORK/body")"
say "      文件編號 $DOC"
check "alice 搜得到（筆數）" 1 "$(search_count alice)"
check "分享所屬群組帶顯示名稱" "企劃組" "$(req alice GET "/api/search?q=$MARK" >/dev/null && jq -r '.results[0].matches[0].sharing.group.name' "$WORK/body")"
check "上傳來源不在清單（chat）" 422 "$(upload alice planning '' chat)"
check "搜尋來源不在清單（chat）" 400 "$(req alice GET "/api/search?source=chat")"
check "bob 搜不到（筆數）" 0 "$(search_count bob)"
check "bob 開啟企劃文件" 404 "$(req bob GET "/api/docs/$DOC")"
HIDDEN_BODY="$(cat "$WORK/body")"
check "不存在的文件" 404 "$(req bob GET /api/docs/doc-does-not-exist)"
# 看不到的文件與不存在的文件，回應必須一模一樣，不然就洩漏了「這份文件存在」。
check "兩種 404 的本文相同" "$HIDDEN_BODY" "$(cat "$WORK/body")"
check "bob 對看不到的文件補傳" 404 "$(upload bob art "$DOC")"
check "補傳被擋後 alice 的版本數" 1 "$(req alice GET "/api/docs/$DOC" >/dev/null && jq '.versions | length' "$WORK/body")"
check "非管理者（alice）撤下" 403 "$(req alice PUT "/api/docs/$DOC/access" -H 'Content-Type: application/json' -d '{"allowed":false}')"
check "dave（管理者）撤下" 204 "$(req dave PUT "/api/docs/$DOC/access" -H 'Content-Type: application/json' -d '{"allowed":false}')"
check "撤下後 alice 搜得到（筆數）" 0 "$(search_count alice)"
check "撤下後 alice 開啟" 404 "$(req alice GET "/api/docs/$DOC")"
check "撤下後 alice 補傳" 404 "$(upload alice planning "$DOC")"
check "dave 恢復" 204 "$(req dave PUT "/api/docs/$DOC/access" -H 'Content-Type: application/json' -d '{"allowed":true}')"
check "恢復後 alice 又搜得到（筆數）" 1 "$(search_count alice)"
check "bob 仍然看不到（筆數）" 0 "$(search_count bob)"

if [ "$FAILS" -gt 0 ]; then say "失敗 $FAILS 項"; exit 1; fi
say "全部通過"
