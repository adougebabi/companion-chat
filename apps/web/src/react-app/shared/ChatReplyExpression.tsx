import {useEffect, useRef, useState, type ReactNode} from 'react';
import {ChevronRightIcon, MessageCircleIcon} from 'lucide-react';
import {Bubble, BubbleContent} from '@/components/ui/bubble';
import {Collapsible, CollapsibleContent, CollapsibleTrigger} from '@/components/ui/collapsible';
import {replyLayout} from '@/lib/reply-parts.mjs';

// One character reply: action lines, one bubble per spoken part and the inner
// voice folded after them. Attachments join the last bubble.
export default function ChatReplyExpression({text, attachments, defaultThoughtOpen}: {text: string; attachments?: ReactNode; defaultThoughtOpen?: boolean}) {
  const {blocks, thoughts} = replyLayout(text);
  const lastBubble = blocks.findLastIndex(block => block.kind === 'bubble');
  const spokenChars = blocks.reduce((sum, block) => sum + (block.kind === 'bubble' ? block.pieces.reduce((n, p) => n + p.text.trim().length, 0) : 0), 0);
  const shortReply = spokenChars > 0 && spokenChars <= 10;
  const [open, setOpen] = useState(Boolean(defaultThoughtOpen));
  const [clippedBelow, setClippedBelow] = useState(false);
  const thoughtRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) { setClippedBelow(false); return; }
    const check = () => {
      const el = thoughtRef.current;
      const scroller = el?.closest<HTMLElement>('.companion-message-list');
      if (!el || !scroller) { setClippedBelow(false); return; }
      const rect = el.getBoundingClientRect();
      const sRect = scroller.getBoundingClientRect();
      setClippedBelow(rect.bottom > sRect.bottom + 4);
    };
    const raf = typeof requestAnimationFrame === 'function' ? requestAnimationFrame(check) : 0;
    const scroller = thoughtRef.current?.closest<HTMLElement>('.companion-message-list');
    scroller?.addEventListener('scroll', check, {passive: true});
    return () => {
      if (raf && typeof cancelAnimationFrame === 'function') cancelAnimationFrame(raf);
      scroller?.removeEventListener('scroll', check);
    };
  }, [open, thoughts.length]);

  return <div className="companion-reply" data-chat-reply="" data-short-reply={shortReply ? "" : undefined}>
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
    {thoughts.length > 0 && <Collapsible ref={thoughtRef} className="companion-reply-thought" open={open} onOpenChange={setOpen}>
      <div className="companion-reply-thought-header">
        <CollapsibleTrigger className="companion-reply-thought-trigger">
          <MessageCircleIcon size={14} aria-hidden="true"/>
          <span>心声</span>
          <ChevronRightIcon size={14} aria-hidden="true" className="companion-reply-thought-chevron"/>
        </CollapsibleTrigger>
        {open && clippedBelow && <button type="button" className="companion-reply-thought-overflow-hint" onClick={() => thoughtRef.current?.scrollIntoView({block: 'end', behavior: 'smooth'})}>
          向下查看 ↓
        </button>}
      </div>
      <CollapsibleContent className="companion-reply-thought-content">
        {thoughts.map((thought, index) => <p key={index}>{thought}</p>)}
      </CollapsibleContent>
    </Collapsible>}
  </div>;
}
