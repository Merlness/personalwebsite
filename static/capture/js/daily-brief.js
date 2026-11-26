const phoenixDate = new Intl.DateTimeFormat("sv-SE", { timeZone: "America/Phoenix" });

export function briefDateToday(now = new Date()) {
  return phoenixDate.format(now);
}

export function parseDailyBrief(markdown) {
  const date = markdown.match(/^Date:\s*(\d{4}-\d{2}-\d{2})\b/m)?.[1];
  const today = markdown.split(/^## Today[ \t]*\r?$/m, 2)[1];
  if (!date || today === undefined) return null;

  const picks = [];
  for (const line of today.split(/\r?\n/)) {
    if (/^#{1,2}[ \t]+/.test(line)) break;
    const item = line.match(/^\s*\d+\.\s+\*\*(.+?)\*\*\s+[—–-]\s+(.+?)\s*$/);
    if (item) picks.push({ name: item[1], summary: item[2] });
    if (picks.length === 5) break;
  }
  return { date, picks };
}
