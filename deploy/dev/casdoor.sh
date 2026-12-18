#!/usr/bin/env bash
# 用 rootless podman 起停本機測試版 Casdoor（僅限本機開發，不要拿去部署）。
# 用法：deploy/dev/casdoor.sh up|down|reset|logs|status
set -euo pipefail

IMAGE="docker.io/casbin/casdoor:2.404.0"
NAME="guildhall-dev-casdoor"
VOLUME="guildhall-dev-casdoor-data"
PORT="${CASDOOR_PORT:-8000}"
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

up() {
  if podman container exists "$NAME"; then
    podman start "$NAME" >/dev/null
  else
    # SQLite 檔放在具名 volume（:U 讓容器內的使用者能寫）；初始資料唯讀掛進去。
    # origin 要和瀏覽器看到的網址一致，ID token 的 iss 才會對得上 server 設定的 issuer。
    podman run -d --name "$NAME" \
      -p "127.0.0.1:${PORT}:8000" \
      -v "${VOLUME}:/data:U" \
      -v "${HERE}/init_data.json:/init_data.json:ro,Z" \
      -e driverName=sqlite \
      -e dataSourceName="file:/data/casdoor.db?cache=shared" \
      -e dbName=casdoor \
      -e initDataFile=/init_data.json \
      -e origin="http://localhost:${PORT}" \
      "$IMAGE" >/dev/null
  fi
  printf '等待 Casdoor 啟動'
  for _ in $(seq 1 60); do
    if curl -fsS "http://localhost:${PORT}/.well-known/openid-configuration" >/dev/null 2>&1; then
      printf '\n已啟動：http://localhost:%s（管理介面預設帳密見 README）\n' "$PORT"
      return 0
    fi
    printf '.'
    sleep 1
  done
  printf '\n逾時，看紀錄：%s logs\n' "$0" >&2
  return 1
}

down() { podman rm -f "$NAME" >/dev/null 2>&1 || true; echo "已停止並移除容器（資料還在 volume，用 reset 一併清掉）"; }
reset() { down; podman volume rm -f "$VOLUME" >/dev/null 2>&1 || true; echo "資料已清除"; }

case "${1:-}" in
  up) up ;;
  down) down ;;
  reset) reset ;;
  logs) podman logs -f "$NAME" ;;
  status) podman ps --filter "name=^${NAME}$" --format '{{.Names}}\t{{.Status}}\t{{.Ports}}' ;;
  *) echo "用法: $0 up|down|reset|logs|status" >&2; exit 2 ;;
esac
