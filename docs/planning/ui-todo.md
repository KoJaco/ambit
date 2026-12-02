# UI todo

Owner observations from using the stage 22 to 25 UI on a second project (Pantry). The owner does
the final styling pass; these are the structure and behaviour changes asked for. Unchecked until done.

## Inbox

- [ ] **Restyle.** Obvious restyle with a distinct surface. Each row leads with "blocking N nodes" at the top, then the title, then the description as muted paragraph text.
- [ ] **Header.** Show "(N waiting)" after the "Inbox" title. Move Refresh into the top header area next to the close button, as an icon button (with an accessible name).
- [ ] **Control-bar button badge.** The Inbox button gets a small notification circle with the count, above and to the right of the icon (like an inbox unread count). Needs the count outside the sheet: fetch `GET /findings` and the build order when the app loads and on model events, not only when the sheet is open.
- [ ] **Warnings and errors.** Warnings and errors for inbox items (refused done, override needed, action failed) each get their own surface: icon on the left, text beside it. Replaces the plain red text under the row.
- [ ] **Refused done (ledger gate).** When Mark done is refused, the message ("ledger gate: node "api" cannot be done: verify evidence is fail ...; pass override with a reason to record it and proceed") shows as raw red text under the row. Give it its own surface with an icon on the left and the text beside it (same treatment as the item above). Also split the server text into a short reason list and the override prompt, instead of one sentence that repeats the API wording.

## Notes
- Source: `frontend/app/components/inbox-sheet.tsx`, `frontend/app/inbox.ts` (row ordering and `blockingText` already exist), `frontend/app/components/ControlBar.tsx` (the button).
- The count for the badge is `buildInbox(...).length`; keep it a pure function so it can be tested without a DOM.
