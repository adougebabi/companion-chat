import { esc, badge } from './controls.js';
import { attributes } from './forms.js';

export function RecordList({ rows, fields, action, attrs = {} }) {
  return `<div data-domain-ui="card" class="card" ${attributes(attrs)}><div data-domain-ui="item" class="lrow small muted">${fields.map(field => `<span class="grow">${esc(field.label)}</span>`).join('')}<span>操作</span></div>${rows.map(row => `<div data-domain-ui="item" class="lrow">${fields.map(field => `<span class="grow">${field.render ? field.render(row) : esc(row[field.key])}</span>`).join('')}${action ? action(row) : ''}</div>`).join('') || '<p class="small muted">当前筛选没有记录。</p>'}</div>`;
}
