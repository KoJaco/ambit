# UI todo

Owner observations from using the stage 22 to 25 UI on a second project (Pantry). The owner does
the final styling pass; these are the structure and behaviour changes asked for. Unchecked until done.

## Inbox

- [x] **Restyle.** Obvious restyle with a distinct surface. Each row leads with "blocking N nodes" at the top, then the title, then the description as muted paragraph text.
- [x] **Header.** Show "(N waiting)" after the "Inbox" title. Move Refresh into the top header area next to the close button, as an icon button (with an accessible name).
- [x] **Control-bar button badge.** The Inbox button gets a small notification circle with the count, above and to the right of the icon (like an inbox unread count). Needs the count outside the sheet: fetch `GET /findings` and the build order when the app loads and on model events, not only when the sheet is open.
- [x] **Warnings and errors.** Warnings and errors for inbox items (refused done, override needed, action failed) each get their own surface: icon on the left, text beside it. Replaces the plain red text under the row.
- [x] **Refused done (ledger gate).** When Mark done is refused, the message ("ledger gate: node "api" cannot be done: verify evidence is fail ...; pass override with a reason to record it and proceed") shows as raw red text under the row. Give it its own surface with an icon on the left and the text beside it (same treatment as the item above). Also split the server text into a short reason list and the override prompt, instead of one sentence that repeats the API wording.
- [x] **Auto-accepted notification.** The separate "Architect accepted" sheet and button are gone. The Inbox shows a grouped "For your information" row with the changes, Mark as seen (localStorage) and Show earlier. Not counted as waiting.

## Run plan

- [x] **Sections.** Waves (open), Human gates and Externals, each collapsible.
- [x] **Waves as tabs.** One tab per wave with done count; no horizontal scroll.
- [x] **Ready now folded in.** Section and summary removed; counts shown for all waves and per wave.
- [x] **Header.** Refresh is an icon button beside close.

## Style pass 2

- [x] **Agent hand-off.** Mark resolved is the owner's; "Ask agent to resolve" assigns the finding (stays open), with Copy prompt and Take back. Agent closes need a reason and show under "For your information".
- [x] **Side sheets** share one frame modelled on the Inbox. Inbox rows have a type icon.
- [x] **Method.** Cards for lint rules, stage gates, auto-accept and model scope; redundant text removed.
- [x] **Model check.** Refresh in the header; intro and counts line removed.
- [x] **Inspector.** Select icons, grouped Settings surface (Advanced), full-width empty add buttons, Danger zone with confirm dialog.
- [x] **Canvas.** Status icon on node cards; bottom bar grouped around the stage without dividers; Nodes and Parts tabs always shown.

## Notes
- Source: `frontend/app/components/inbox-sheet.tsx`, `frontend/app/inbox.ts` (row ordering and `blockingText` already exist), `frontend/app/components/ControlBar.tsx` (the button).
- The count for the badge is `buildInbox(...).length`; keep it a pure function so it can be tested without a DOM.
