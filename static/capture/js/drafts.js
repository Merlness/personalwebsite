// pulse/today-drafts.md, written by the morning run: the words of each of
// the day's five drafts, so the app can show them, copy them, and open the
// exact draft in Gmail.
//
//   ## Full Name
//   Draft: r-1485460178792830021 | Thread: 1a234630ab6c85e0 | To: a@b.com
//   Subject: Re: Great meeting you
//
//   Hi Tammy, ...

const GMAIL = "https://mail.google.com/mail/?authuser=merl@bennusystems.com";

// Gmail opens a reply draft at #all?compose=thread-f:<thread id in
// decimal>+msg-a:<draft id>. The Discord bot builds the same link
// (internal/claudia/threads.go GmailLink).
export function draftLink(thread, draftId) {
  if (!/^[0-9a-f]{12,20}$/.test(thread || "")) return null;
  if (!/^r-?\d{6,}$/.test(draftId || "")) return `${GMAIL}#all/${thread}`;
  return `${GMAIL}#all?compose=thread-f:${BigInt("0x" + thread).toString(10)}%2Bmsg-a:${draftId}`;
}

export function parseDrafts(md) {
  const out = {};
  const date = (md || "").match(/^Date:\s*(\d{4}-\d{2}-\d{2})/m)?.[1] || null;
  const parts = (md || "").split(/^## /m).slice(1);
  for (const part of parts) {
    const lines = part.split(/\r?\n/);
    const name = lines.shift().trim();
    if (!name) continue;
    let draftId = null, thread = null, to = "", subject = "";
    let i = 0;
    for (; i < lines.length; i++) {
      const l = lines[i];
      if (/^Draft:/i.test(l)) {
        draftId = l.match(/Draft:\s*(r-?\d{6,})/i)?.[1] || null;
        thread = l.match(/Thread:\s*([0-9a-f]{12,20})/i)?.[1] || null;
        to = l.match(/To:\s*([^|]+)/i)?.[1].trim() || "";
      } else if (/^Subject:/i.test(l)) {
        subject = l.replace(/^Subject:\s*/i, "").trim();
      } else if (l.trim() === "" && (draftId || subject)) {
        i++;
        break;
      }
    }
    const body = lines.slice(i).join("\n").trim();
    out[name.toLowerCase()] = { name, draftId, thread, to, subject, body, link: draftLink(thread, draftId) };
  }
  return { date, byName: out };
}
