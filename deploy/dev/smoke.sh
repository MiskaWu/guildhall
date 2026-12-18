#!/usr/bin/env bash
# 對跑在本機的 server 與測試版 Casdoor 走一遍登入：
# 登入前 401 → 登入 → /api/me 帶出群組 → 登出 → 再 401。
# 瀏覽器在 Casdoor 登入頁做的事是呼叫它的 /api/login，這裡直接呼叫同一支。
# 用法：deploy/dev/smoke.sh [使用者名稱，預設 alice]
# 後端若用 server.dev-vite.yaml 啟動（public_url 是 :5173），要告訴它：
#   ORIGIN=http://localhost:5173 deploy/dev/smoke.sh bob
set -euo pipefail

APP="${APP_URL:-http://localhost:8080}"
IDP="${IDP_URL:-http://localhost:8000}"
ORIGIN="${ORIGIN:-$APP}" # 改狀態請求要帶的 Origin，必須等於後端設定的 public_url
USER_NAME="${1:-alice}"
JAR="$(mktemp)"
trap 'rm -f "$JAR"' EXIT

say() { printf '%s\n' "$*"; }
status() { curl -s -o /dev/null -w '%{http_code}' -b "$JAR" -c "$JAR" "$@"; }

say "登入前 /api/me → $(status "$APP/api/me")（應為 401）"

# 1. 從應用程式開始登入，拿到導向 Casdoor 的網址（含 state、nonce、PKCE）
LOC="$(curl -s -o /dev/null -w '%{redirect_url}' -b "$JAR" -c "$JAR" "$APP/auth/login?next=/search")"
query_param() { printf '%s' "$LOC" | tr '?&' '\n\n' | grep "^$1=" | head -1 | cut -d= -f2-; }
STATE="$(query_param state)"

# 2. 在 Casdoor 用帳密登入，換到授權碼
BODY="{\"application\":\"guildhall-dev\",\"organization\":\"dev-org\",\"username\":\"${USER_NAME}\",\"password\":\"dev-password\",\"type\":\"code\",\"autoSignin\":false}"
LOGIN_URL="$IDP/api/login?clientId=$(query_param client_id)&responseType=code&redirectUri=$(query_param redirect_uri)&type=code&scope=$(query_param scope)&state=${STATE}&nonce=$(query_param nonce)&code_challenge_method=S256&code_challenge=$(query_param code_challenge)"
RESP="$(curl -s -X POST -H 'Content-Type: application/json' -d "$BODY" "$LOGIN_URL")"
CODE="$(printf '%s' "$RESP" | jq -er 'select(.status=="ok") | .data')" || { say "Casdoor 登入失敗: $RESP"; exit 1; }

# 3. 帶著授權碼回到應用程式
CB="$(curl -s -o /dev/null -w '%{http_code} %{redirect_url}' -b "$JAR" -c "$JAR" "$APP/auth/callback?code=${CODE}&state=${STATE}")"
say "回呼 → ${CB}（應為 302 導向 /search）"

say "登入後 /api/me →"
curl -s -b "$JAR" -c "$JAR" "$APP/api/me" | jq -c .

say "跨站登出（Origin 不對）→ $(status -X POST -H 'Origin: https://evil.example' "$APP/auth/logout")（應為 403）"
say "登出 → $(status -X POST -H "Origin: $ORIGIN" "$APP/auth/logout")（應為 204）"
say "登出後 /api/me → $(status "$APP/api/me")（應為 401）"
