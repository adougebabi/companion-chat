import test from 'node:test';
import assert from 'node:assert/strict';
import {parseReplyParts, replyLayout} from '../src/lib/reply-parts.mjs';

test('canonical reply text lays out as action line, bubbles and inner voice', () => {
  const layout = replyLayout('（把杯子放回桌上，停了一会儿。）没有。\n只是觉得，你可以早点告诉我。（心声：其实在意的，是他有没有把我的话放在心上。）');
  assert.deepEqual(layout, {
    blocks: [
      {kind: 'action', text: '把杯子放回桌上，停了一会儿。'},
      {kind: 'bubble', pieces: [{kind: 'speech', text: '没有。'}]},
      {kind: 'bubble', pieces: [{kind: 'speech', text: '只是觉得，你可以早点告诉我。'}]},
    ],
    thoughts: ['其实在意的，是他有没有把我的话放在心上。'],
  });
});

test('one legacy bubble with interleaved actions and thoughts is split by sentence position', () => {
  const layout = replyLayout('（低头搅了搅咖啡）嗯……其实我也没生气。（抬眼看了你一下）就是有点在意，我（顿了顿）只是不想吵。（心里想：有点委屈）算了');
  assert.deepEqual(layout.blocks, [
    {kind: 'action', text: '低头搅了搅咖啡'},
    {kind: 'bubble', pieces: [{kind: 'speech', text: '嗯……其实我也没生气。'}]},
    {kind: 'action', text: '抬眼看了你一下'},
    {kind: 'bubble', pieces: [{kind: 'speech', text: '就是有点在意，我'}, {kind: 'action', text: '顿了顿'}, {kind: 'speech', text: '只是不想吵。'}]},
    {kind: 'bubble', pieces: [{kind: 'speech', text: '算了'}]},
  ]);
  assert.deepEqual(layout.thoughts, ['有点委屈']);
});

test('plain text and unbalanced parentheses stay one speech bubble', () => {
  assert.deepEqual(replyLayout('好呀，明天见'), {blocks: [{kind: 'bubble', pieces: [{kind: 'speech', text: '好呀，明天见'}]}], thoughts: []});
  assert.deepEqual(parseReplyParts('我想说（但是没说完'), [{type: 'speech', text: '我想说（但是没说完'}]);
  assert.deepEqual(replyLayout('（沉默）').blocks, [{kind: 'action', text: '沉默'}]);
});

test('legacy labelled reply lines preserve bubble boundaries and standalone narration',()=>{
 const layout=replyLayout('speech:好\naction：点头\nspeech:走吧\nthought:快下雨了');
 assert.deepEqual(layout.blocks,[{kind:'bubble',pieces:[{kind:'speech',text:'好'}]},{kind:'action',text:'点头'},{kind:'bubble',pieces:[{kind:'speech',text:'走吧'}]}]);
 assert.deepEqual(layout.thoughts,['快下雨了']);
 assert.equal(replyLayout('他说 action: 点头').blocks[0].pieces[0].text,'他说 action: 点头');
 assert.deepEqual(parseReplyParts('（想起\naction:旧稿）'),[{type:'action',text:'想起\naction:旧稿'}]);
});

test('<thought> tags fold into thoughts outside code blocks without leaking tags', () => {
  const layout = replyLayout('嗯，好。\n<thought>其实有点紧张。\n\n但还是想见你。</thought>');
  assert.deepEqual(layout.blocks, [{kind: 'bubble', pieces: [{kind: 'speech', text: '嗯，好。'}]}]);
  assert.deepEqual(layout.thoughts, ['其实有点紧张。\n\n但还是想见你。']);
  const fenced = replyLayout('代码示例：\n```\n<thought>keep</thought>\n```');
  assert.deepEqual(fenced.thoughts, []);
  assert.ok(fenced.blocks.some(b => b.kind === 'bubble' && b.pieces.some(p => p.text.includes('<thought>keep</thought>'))));
});
