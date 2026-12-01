
import {currentActivityDisplay} from './schedule-presentation.mjs';

export const nowEmptyText = '此刻还没有可显示的状态';
const technicalValue = /^(?:(?:res|world_item|world|place|req)_[a-z\d_-]+(?:\s*·\s*v\d+(?:\.\d+)*)?|(?:fluctlight\.[a-z\d.-]+\.)?v\d+(?:\.\d+)*)$/i;

// Only replace standalone technical values. Leave descriptive text intact.
export function nowStateText(value: unknown, label: string) {
  if (typeof value !== 'string') return '';
  const text = value.trim();
  return technicalValue.test(text) ? `${label}详情待确认` : text;
}

export function nowStateSummary(character: {activity?: unknown; location?: unknown; mood?: unknown}) {
  return {
    activity: currentActivityDisplay(nowStateText(character.activity, '活动')),
    location: nowStateText(character.location, '地点'),
    mood: nowStateText(character.mood, '心情'),
  };
}
