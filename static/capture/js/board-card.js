// The score card on Today. The rules live in board.js; this file is only their
// DOM. Names and trash talk are typed by other people, so all of it goes in as
// text.

import { boardHeadline, boardIsCurrent, nextMoves, readLabel } from "./board.js";

const LIVE_BOARD = "https://claude.ai/artifact/FKEUZhU2V16eyptNnghFhM";

const oneDecimal = (n) => Math.round(n * 10) / 10;

// What to do next, for the Score tab. Null when there is no score this week.
export function nextMovesCard(el, board, today) {
  if (!boardIsCurrent(board, today) || !board.sides[0].habits.length) return null;
  const card = el("div", "card board-next");
  const moves = nextMoves(board.sides[0]);
  if (!moves.length) card.appendChild(el("p", "muted", "Every habit is full. Nothing left to do this week."));
  for (const m of moves) {
    const row = el("div", "board-habit");
    const name = el("span");
    name.append(el("b", "", m.name), el("div", "muted small", `${[oneDecimal(m.left), m.unit].filter(Boolean).join(" ")} to go`));
    // One cardio point pays almost nothing, so a tiny step shows the whole gain.
    const oneAtATime = m.left > 1 && m.each >= 0.5;
    const pays = oneAtATime ? `+${oneDecimal(m.each)} each` : `+${oneDecimal(m.all)}`;
    row.append(name, el("span", "", pays));
    card.appendChild(row);
  }
  return card;
}

export function createBoardCard({ el, iconLink }) {
  // Today repaints each time the app comes to the front; an open card stays open.
  let open = false;

  function scoreRow(side) {
    const row = el("div", `board-row ${side.name.toLowerCase()}`);
    const bar = el("div", "bar");
    const fill = el("i");
    fill.style.width = `${side.pct ?? 0}%`;
    bar.appendChild(fill);
    row.append(el("span", "", side.name), bar, el("span", "board-pct", side.pct === null ? "Not in yet" : `${side.pct}%`));
    return row;
  }

  function habitRow(h) {
    const row = el("div", "board-habit");
    const count = [`${oneDecimal(h.done)} of ${oneDecimal(h.target)}`, h.unit].filter(Boolean).join(" ");
    row.append(el("span", "", (h.done >= h.target ? "✓ " : "") + h.name), el("span", "muted", count));
    return row;
  }

  return function boardCard(board, today) {
    const current = boardIsCurrent(board, today);
    // A dated "as of" can push the headline to two lines; the trash talk then
    // gives up one so the card stays small.
    const dated = current && !board.read.startsWith(today);
    const card = el("details", dated ? "card board dated" : "card board");
    card.open = open;
    card.ontoggle = () => { open = card.open; };

    const summary = el("summary");
    const top = el("div", "board-top");
    top.appendChild(el("b", "", boardHeadline(board, today)));
    summary.appendChild(top);
    const body = el("div", "board-body");
    if (current) {
      top.appendChild(el("span", "muted small board-read", readLabel(board, today)));
      for (const side of board.sides) summary.appendChild(scoreRow(side));
      const says = board.sides[1].says;
      if (says) summary.appendChild(el("div", "board-says", `"${says}"`));
      for (const side of board.sides) {
        body.appendChild(el("div", "section-h", side.name));
        for (const h of side.habits) body.appendChild(habitRow(h));
      }
    }
    const chevron = el("span", "chev board-chev", "›");
    chevron.setAttribute("aria-hidden", "true");
    top.appendChild(chevron);
    body.appendChild(iconLink("arrow", "Open the live board", LIVE_BOARD));
    card.append(summary, body);
    return card;
  };
}
