# Design rules for merlmartin.com

The site is a night star chart that opens into photographs. Keep these rules when a page changes.

## Color
- Base: night `#04060e`, paper ink `#f3e9d2`, soft text `#b8b3a6`. Purple, pink and marigold belong to the top stripes, the paper flags and the star chart.
- A story or collection page takes its colors from its own photo (`internal/photo/palette.go`). Text always keeps a contrast of 7:1 or more on the page color.
- To set colors by hand, add `colors:` to the front matter of the story (`ground`, `ink`, `soft`, `accent`, `line`).
- The road trip page has its own palette for each stop. Accents used as text go through `photo.Readable`.

## Photos
- The photo leads. Lists show it bright, 3:2, with the title below or beside it, never on it.
- A story opens on its first `linked_photos` entry, full width. `focus:` sets the crop. The body does not repeat that photo.
- Galleries never crop. Every photo has a description and a size, and loads the 600 px copy first.

## Type
- Fraunces for titles and text, DM Mono for dates, menu and coordinates.
- Opening titles are light (300) and large. Text is 1.1 to 1.2rem, at most 62 characters a line.
- No text below 12 px outside the star chart. No labels above titles.

## Motion
- One idea: the photo you select travels to the next page and back (`travelScript` in `layout.templ`). The road trip page has its own opening, so it only fades in.
- The star chart keeps its own flights. The two never run together.
- The route on the Journeys list draws once. Nothing loops except the sky.
- Every motion can be skipped, and reduced motion turns it off. Every page works without JavaScript.

## Pages
- `internal/pages` builds each page for the local server and for the static export. Change a page there or in its template, never in only one of the two.
