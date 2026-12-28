#!/bin/sh
set -eu

port=${1:-0}
if [ "$port" = '{{port}}' ]; then
  port=0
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

# 端口 0 由系统分配，Vite 在监听成功后输出实际 URL。
export CI=true
exec node --input-type=module - "$port" <<'JS'
import { preview } from 'vite'

const port = Number(process.argv[2])
if (!Number.isInteger(port) || port < 0 || port > 65535) {
  console.error('preview 端口必须是 0 到 65535 的整数。')
  process.exit(1)
}

try {
  const server = await preview({
    preview: { host: '127.0.0.1', port, strictPort: true },
  })
  server.printUrls()
} catch (error) {
  if (error.syscall !== 'listen' || error.code !== 'EPERM') throw error
  console.error('preview 受限：沙箱禁止监听本地端口（EPERM），无法验证 HTTP 200。')
  process.exit(0)
}
JS
