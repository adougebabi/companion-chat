#!/usr/bin/env node
import {createServer} from 'vite';
import {fileURLToPath} from 'node:url';
import {tmpdir} from 'node:os';
import {join} from 'node:path';

const args = process.argv.slice(2);
const portIndex = args.indexOf('--port');
const port = Number(portIndex >= 0 ? args[portIndex+1] :
  args.find(arg=>arg.startsWith('--port='))?.slice(7) ?? process.env.UI_MOBILE_PORT ?? process.env.PORT ?? 5197);
if (!Number.isInteger(port) || port < 1024 || port > 65535) throw new Error('预览端口须为 1024 至 65535 的整数');

process.env.VITE_API_SCENARIOS = '0';
delete process.env.VITE_DEV_API_PROXY_TARGET;
for (const name of ['CREATION','PROFILE','WORLD','PEOPLE','FEED','MEDIA','STUDIO','MANAGEMENT','DIARY','GROWTH']) {
  process.env['FLUCTLIGHT_UI_FIXTURE_'+name] = 'normal';
}
process.env.FLUCTLIGHT_UI_FIXTURE_WARDROBE_WORLD = '1';
process.env.FLUCTLIGHT_UI_FIXTURE_TELEMETRY ??= join(tmpdir(),`fixture-${process.pid}.json`);
const {handleFixtureRequest} = await import('../test/fixtures/ui-quality-server.mjs');
export const previewConfig = {
  root: fileURLToPath(new URL('../',import.meta.url)),
  server: {host:'127.0.0.1', port, strictPort:true},
  plugins: [{
    name:'local-workspace-fixture',
    configureServer(vite) {
      vite.middlewares.use((req,res,next)=>{
        if (/^\/(api|auth|health)(\/|\?|$)/.test(req.url)) return handleFixtureRequest(req,res);
        next();
      });
    },
  }],
};

if (import.meta.main) {
  const server = await createServer(previewConfig);
  await server.listen();
  server.printUrls();
  for (const signal of ['SIGINT','SIGTERM']) process.once(signal,()=>server.close());
}
