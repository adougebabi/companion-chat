// Presentation of one character reply. Core stores the reply as canonical
// text: speech as is (consecutive speech separated by a newline), actions as
// （…） and the inner voice as （心声：…）. Older replies use the same
// parentheses for actions, so they render through the same rules.

const thoughtPrefixes = ['心声：', '心声:', '心想：', '心想:', '内心：', '内心:', '心里想：', '心里想:', 'OS：', 'OS:', 'os：', 'os:'];
// An action between two speech parts stays inside the bubble unless the speech
// before it ends a sentence; splitting mid-sentence would break one utterance.
const sentenceEnd = /[。！？!?…~～」』”"）)\n]\s*$/;

/** @typedef {{type:'speech'|'action'|'thought', text:string}} ReplyPart */
/** @typedef {{kind:'speech'|'action', text:string}} BubblePiece */
/** @typedef {{kind:'action', text:string} | {kind:'bubble', pieces:BubblePiece[]}} ReplyBlock */

/** @param {string} text @returns {ReplyPart[]} */
export function parseReplyParts(text) {
  /** @type {ReplyPart[]} */
  const parts = [];
  const chars = Array.from(String(text || ''));
  let speech = '';
  const flush = () => {
    if (speech.trim()) parts.push({type: 'speech', text: speech});
    speech = '';
  };
  for (let index = 0; index < chars.length; index++) {
    if (chars[index] !== '（') {
      speech += chars[index];
      continue;
    }
    let depth = 0, end = -1;
    for (let cursor = index; cursor < chars.length; cursor++) {
      if (chars[cursor] === '（') depth++;
      else if (chars[cursor] === '）' && --depth === 0) {
        end = cursor;
        break;
      }
    }
    if (end < 0) {
      speech += chars.slice(index).join('');
      break;
    }
    const inner = chars.slice(index + 1, end).join('').replace(/[（）]/g, '').trim();
    index = end;
    if (!inner) continue;
    flush();
    const prefix = thoughtPrefixes.find(value => inner.startsWith(value));
    parts.push(prefix ? {type: 'thought', text: inner.slice(prefix.length).trim()} : {type: 'action', text: inner});
  }
  flush();
  return parts.filter(part => part.text.trim());
}

/**
 * Lays a reply out as action lines and chat bubbles; inner-voice parts are
 * gathered for one collapsible block after the reply.
 * @param {string} text
 * @returns {{blocks: ReplyBlock[], thoughts: string[]}}
 */
export function replyLayout(text) {
  const parts = parseReplyParts(text);
  /** @type {ReplyBlock[]} */
  const blocks = [];
  /** @type {string[]} */
  const thoughts = [];
  /** @type {BubblePiece[] | null} */
  let bubble = null;
  const visible = parts.filter(part => part.type !== 'thought');
  for (const part of parts) {
    if (part.type === 'thought') {
      thoughts.push(part.text);
      bubble = null;
      continue;
    }
    if (part.type === 'action') {
      const position = visible.indexOf(part);
      const before = visible[position - 1], after = visible[position + 1];
      const inline = bubble && before?.type === 'speech' && after?.type === 'speech' && !sentenceEnd.test(before.text);
      if (inline && bubble) bubble.push({kind: 'action', text: part.text});
      else {
        bubble = null;
        blocks.push({kind: 'action', text: part.text});
      }
      continue;
    }
    const lines = part.text.split('\n');
    lines.forEach((line, index) => {
      if (index > 0) bubble = null;
      if (!line.trim()) return;
      if (!bubble) {
        bubble = [];
        blocks.push({kind: 'bubble', pieces: bubble});
      }
      bubble.push({kind: 'speech', text: bubble.length ? line : line.trimStart()});
    });
  }
  for (const block of blocks) {
    if (block.kind !== 'bubble') continue;
    const last = block.pieces.at(-1);
    if (last?.kind === 'speech') last.text = last.text.trimEnd();
  }
  return {blocks, thoughts};
}
