// Interactive workout card helpers: parse the plan into checkable items and
// compose a natural-language log entry for pulse/workout-capture.md.

const EXERCISE_SECTION = /^(?:warm[- ]up|block [a-z]|finisher|cool[- ]down)(?:[,:].*)?$/i;
const WORKOUT_OPTIONS = /^(?:swap|home plan|adjustment)(?:[,:].*)?$/i;

// The original phone cards have a PLAN marker. Current cards start directly
// with named exercise sections and put substitutions after the main work.
export function parseWorkoutPlan(card) {
  const lines = card.split("\n");
  const marker = lines.findIndex((line) => line.trim() === "PLAN");
  const start = marker >= 0 ? marker : lines.findIndex((line) => EXERCISE_SECTION.test(line.trim()));
  if (start === -1) return { introduction: card.trim(), items: [], options: "" };

  const items = [];
  let group = "";
  let options = "";
  const firstExerciseLine = marker >= 0 ? start + 1 : start;
  for (let i = firstExerciseLine; i < lines.length; i++) {
    const line = lines[i].trim();
    if (line === "ACTUALS") break;
    if (line === "ADJUSTMENT" || (marker < 0 && WORKOUT_OPTIONS.test(line))) {
      const actuals = lines.findIndex((entry, index) => index > i && entry.trim() === "ACTUALS");
      options = lines.slice(i, actuals < 0 ? lines.length : actuals).join("\n").trim();
      break;
    }
    if (line.startsWith("- ")) {
      items.push({ group, text: line.slice(2).trim() });
    } else if (line.endsWith(":") || EXERCISE_SECTION.test(line)) {
      group = line;
    }
  }
  return { introduction: lines.slice(0, start).join("\n").trim(), items, options };
}

export function buildWorkoutLog({ day, readiness, hipBefore, hipAfter, adjustment, completed, skipped, notes }) {
  const parts = [`Workout log. ${day}.`];
  if (adjustment && adjustment !== "100") parts.push(`Ran at ${adjustment}%.`);
  if (readiness) parts.push(`Readiness ${readiness}%.`);
  if (hipBefore || hipAfter) parts.push(`Hip before ${hipBefore || "?"}/10, after ${hipAfter || "?"}/10.`);
  if (completed.length) parts.push(`Completed: ${completed.join("; ")}.`);
  if (skipped.length) parts.push(`Skipped: ${skipped.join("; ")}.`);
  if (notes) parts.push(`Notes: ${notes}`);
  return parts.join(" ");
}
