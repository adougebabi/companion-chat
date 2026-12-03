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
