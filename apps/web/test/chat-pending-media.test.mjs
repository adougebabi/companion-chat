import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import { fileURLToPath } from 'node:url';
import { createServer } from './support/module-server.mjs';
import { installDOM } from './helpers/react-dom.mjs';

const env = installDOM();
const vite = await createServer({
  root: fileURLToPath(new URL('../', import.meta.url)),
  appType: 'custom',
  logLevel: 'silent',
  server: { middlewareMode: true },
});
const load = (path) => vite.ssrLoadModule('/src/' + path);
test.after(async () => {
  await vite.close();
  env.restore();
});

const { BrowserClient } = await vite.ssrLoadModule(
  '/@fs' + fileURLToPath(new URL('../../../packages/browser-client/src/index.ts', import.meta.url)),
);
const { createConversationController } = await load('state/conversation.ts');

test('conversation controller tracks pendingMedia lifecycle from generating to completed/failed', async () => {
  const originalDirect = BrowserClient.prototype.directConversation;
  const originalMessages = BrowserClient.prototype.messages;
  const store = createConversationController();
  store.fluctlights = [{ id: 'fl-1', identity: { name: '雨禾' } }];

  let phase = 'generating';
  const basePage = (pendingMedia, messages = []) => ({
    conversation: { id: 'conv-1', createdByActorId: 'human-1', revision: 1, createdAt: '2026-12-04T06:00:00Z', updatedAt: '2026-12-04T06:00:00Z' },
    participants: [],
    messages,
    nextBeforeSequence: null,
    pendingMedia,
  });

  BrowserClient.prototype.directConversation = async () =>
    basePage([{ id: 'pending_media_1', fluctlightId: 'fl-1', status: 'generating', createdAt: '2026-12-04T06:00:00Z' }]);
  BrowserClient.prototype.messages = async () => {
    if (phase === 'failed') {
      return basePage([{ id: 'pending_media_1', fluctlightId: 'fl-1', status: 'failed', createdAt: '2026-12-04T06:00:00Z' }]);
    }
    return basePage([], [
      {
        id: 'msg-media-1',
        conversationId: 'conv-1',
        sequence: 2,
        authorActorId: 'fl-1',
        kind: 'media_reference',
        text: '图片已生成。',
        attachmentRefs: ['asset_1'],
        createdAt: '2026-12-04T06:00:05Z',
      },
    ]);
  };

  try {
    await store.selectFluctlight('fl-1');
    assert.equal(store.pendingMedia.length, 1);
    assert.equal(store.pendingMedia[0].status, 'generating');
    assert.equal(store.hasGeneratingMedia, true);

    phase = 'failed';
    await store.refreshActiveTurn(false);
    assert.equal(store.pendingMedia.length, 1);
    assert.equal(store.pendingMedia[0].status, 'failed');
    assert.equal(store.hasGeneratingMedia, false);

    phase = 'completed';
    await store.refreshActiveTurn(true);
    assert.equal(store.pendingMedia.length, 0);
    assert.equal(store.messages.length, 1);
    assert.deepEqual(store.messages[0].attachmentRefs, ['asset_1']);
  } finally {
    BrowserClient.prototype.directConversation = originalDirect;
    BrowserClient.prototype.messages = originalMessages;
  }
});

test('ChatPage renders Skeleton without text for generating media, compact card for failed media, and hides when turn failed', () => {
  const chat = fs.readFileSync(
    new URL('../src/react-app/pages/ChatPage.tsx', import.meta.url),
    'utf8',
  );
  const css = fs.readFileSync(
    new URL('../src/styles/replica-chat.css', import.meta.url),
    'utf8',
  );
  assert.match(chat, /data-pending-media="generating"/);
  assert.match(chat, /<Skeleton className="companion-message-image-skeleton"\s*\/>/);
  assert.match(chat, /className="companion-message-image-skeleton-icon"/);
  assert.doesNotMatch(chat, /正在生成图片…/);
  assert.match(chat, /className="companion-message-image-failed"/);
  assert.match(chat, /<span>图片生成失败，未能送达<\/span>/);
  assert.doesNotMatch(chat, /<span>图片生成失败<\/span>/);
  assert.match(chat, /!latestTurnFailed/);
  assert.match(css, /aspect-ratio:\s*4\s*\/\s*3/);
});
