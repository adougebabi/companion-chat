import type {ReactNode} from 'react';
import {ChevronRightIcon, MessageCircleIcon} from 'lucide-react';
import {Bubble, BubbleContent} from '@/components/ui/bubble';
import {Collapsible, CollapsibleContent, CollapsibleTrigger} from '@/components/ui/collapsible';
import {replyLayout} from '@/lib/reply-parts.mjs';

// One character reply: action lines, one bubble per spoken part and the inner
// voice folded after them. Attachments join the last bubble.
export default function ChatReplyExpression({text, attachments, defaultThoughtOpen}: {text: string; attachments?: ReactNode; defaultThoughtOpen?: boolean}) {
  const {blocks, thoughts} = replyLayout(text);
  const lastBubble = blocks.findLastIndex(block => block.kind === 'bubble');
  return <div className="companion-reply" data-chat-reply="">
    {blocks.map((block, index) => block.kind === 'action'
      ? <p key={index} className="companion-reply-action">{block.text}</p>
      : <Bubble key={index} className="replica-message-bubble" variant="outline" align="start">
        <BubbleContent className="companion-bubble">
          {block.pieces.map((piece, position) => piece.kind === 'action'
            ? <span key={position} className="companion-reply-inline-action">{piece.text}</span>
            : <span key={position}>{piece.text}</span>)}
          {index === lastBubble && attachments}
        </BubbleContent>
      </Bubble>)}
    {lastBubble < 0 && attachments && <Bubble className="replica-message-bubble" variant="outline" align="start">
      <BubbleContent className="companion-bubble">{attachments}</BubbleContent>
    </Bubble>}
    {thoughts.length > 0 && <Collapsible className="companion-reply-thought" defaultOpen={defaultThoughtOpen}>
      <CollapsibleTrigger className="companion-reply-thought-trigger">
        <MessageCircleIcon size={14} aria-hidden="true"/>
        <span>心声</span>
        <ChevronRightIcon size={14} aria-hidden="true" className="companion-reply-thought-chevron"/>
      </CollapsibleTrigger>
      <CollapsibleContent className="companion-reply-thought-content">
        {thoughts.map((thought, index) => <p key={index}>{thought}</p>)}
      </CollapsibleContent>
    </Collapsible>}
  </div>;
}
