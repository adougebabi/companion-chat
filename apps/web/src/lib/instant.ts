// Product reading times are always Beijing time. This is presentation only;
// callers keep their original ISO value, business timezone and provenance.
export function formatBeijingInstant(value: unknown): string {
  if (!value) return "未记录";
  if (typeof value !== "string" || !Number.isFinite(Date.parse(value))) return "时间未知";
  // A calendar date is a key, not an instant to shift across timezones.
  if (/^\d{4}-\d{2}-\d{2}$/.test(value)) return value;
  const parts = new Intl.DateTimeFormat("en-CA", {
    timeZone: "Asia/Shanghai", year: "numeric", month: "2-digit", day: "2-digit",
    hour: "2-digit", minute: "2-digit", hourCycle: "h23",
  }).formatToParts(new Date(value));
  const fields = Object.fromEntries(parts.map(part => [part.type, part.value]));
  return `${fields.year}-${fields.month}-${fields.day} ${fields.hour}:${fields.minute} (北京时间)`;
}

export function formatChineseDate(value: unknown): string {
  if (!value) return "未记录";
  if (typeof value !== "string") return "时间未知";
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value.trim());
  if (match) return `${match[1]}年${Number(match[2])}月${Number(match[3])}日`;
  if (!Number.isFinite(Date.parse(value))) return "时间未知";
  const parts = new Intl.DateTimeFormat("en-CA", {
    timeZone: "Asia/Shanghai", year: "numeric", month: "numeric", day: "numeric",
  }).formatToParts(new Date(value));
  const fields = Object.fromEntries(parts.map(part => [part.type, part.value]));
  return `${fields.year}年${Number(fields.month)}月${Number(fields.day)}日`;
}

export function formatChineseInstant(
  value: unknown,
  options: { includeSeconds?: boolean } = {},
): string {
  if (!value) return "未记录";
  if (typeof value !== "string" || !Number.isFinite(Date.parse(value))) return "时间未知";
  if (/^\d{4}-\d{2}-\d{2}$/.test(value.trim())) return formatChineseDate(value);
  const parts = new Intl.DateTimeFormat("en-CA", {
    timeZone: "Asia/Shanghai", year: "numeric", month: "numeric", day: "numeric",
    hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23",
  }).formatToParts(new Date(value));
  const fields = Object.fromEntries(parts.map(part => [part.type, part.value]));
  const time = options.includeSeconds
    ? `${fields.hour}:${fields.minute}:${fields.second}`
    : `${fields.hour}:${fields.minute}`;
  return `${fields.year}年${Number(fields.month)}月${Number(fields.day)}日 ${time}（北京时间）`;
}
