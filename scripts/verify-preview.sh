#!/bin/sh
set -eu

port=${1:-4173}
if [ "$port" = '{{port}}' ]; then
  port=4173
fi
if ! command -v node >/dev/null || [ ! -x apps/web/node_modules/.bin/vite ]; then
  echo 'preview 缺少 Node.js 或 apps/web 的 Vite 依赖，请准备 Node 24.12+ 并在仓库根目录运行 pnpm install --offline --frozen-lockfile。' >&2
  exit 1
fi
cd apps/web
if [ ! -s dist/index.html ]; then
  echo 'preview 缺少构建产物 apps/web/dist/index.html，请在 apps/web 运行 ./node_modules/.bin/vite build。' >&2
  exit 1
fi

# 前台运行，验收器通过 GET / 判断就绪。端口冲突必须失败。
CI=true ./node_modules/.bin/vite preview --host 127.0.0.1 --port "$port" --strictPort &
pid=$!
trap 'kill -TERM "$pid" 2>/dev/null || true; wait "$pid" || true; exit 0' TERM INT
wait "$pid"
