# Assignment density slider plan

## Goal

Let users control the density of automatically assigned ordinary photos while
giving every favorite photo its own book page

Assignment and Layout remain separate editing steps. Layout-aware pagination
and recursive partitioning are deferred until a layout evaluator exists

## Behavior

- Use a native range input from 1 to 8, with a default of 4
- Display the selected number of ordinary photos per page
- Treat density as the maximum ordinary-photo count for automatic pages, not an exact book-wide average
- Moving the slider does not modify saved pages or photo assignments
- Apply and save the selected density per project when Auto Assign is clicked
- Auto Assign replaces existing pages and manual assignments in a fresh run
- Save density and the rebuilt book atomically
- Reloading before applying restores the previously saved density
- Entering Assign automatically rebuilds when included photos exist but none are assigned, using the saved density (default 4)

## Automatic assignment rules

1. Select included photos only
2. Sort by capture date/time, with stable photo-ID tie-breaking
3. Put unknown-date photos together at the end, ordered by photo ID
4. Keep event groups separate using the current day, three-hour gap, and 25 km GPS-jump rules
5. Within an event, fill ordinary-photo pages up to the selected density
6. On encountering a favorite, finish the current ordinary-photo page and allocate a new page containing only that favorite
7. Resume ordinary-photo allocation on a new page

Consecutive favorites each receive a separate page. Photos before and after a
favorite are not combined across it, because doing so would break chronological
page order

Example at density 4:

```text
Ordinary A, Ordinary B, Favorite C, Ordinary D, Ordinary E

Page 1: A, B
Page 2: C
Page 3: D, E
```

## Manual editing

- Favorite is a property of a photo, not a page type or page flag
- Users may manually place other photos on a favorite photo's page
- Users may manually exceed the selected density
- Changing favorites does not automatically rebuild the book
- Empty pages remain after manual editing
- Revisiting Assign rebuilds an entirely unassigned book even if empty pages remain; partial assignments preserve manual edits
- Omitted photos are immediately unassigned and hidden from the tray

## Implementation

- Store density on the project in the original SQLite schema
- Validate the 1–8 range on the server and in the assignment planner
- Associate the range input with the Auto Assign form using native HTML form ownership
- Use a small input listener only to update the displayed draft value
- Keep native submission working when JavaScript is disabled
- Use HTMX to refresh the assignment overview after applying
- Describe favorite photos as receiving their own page on Auto Assign

## Verification

- Verify densities 1, 2, 4, and 8 produce the expected ordinary-photo groups
- Reject invalid density without changing settings or assignments
- Verify favorite isolation, chronology, event boundaries, and deterministic output
- Verify manual overrides remain possible
- Verify density persists per project without leaking between projects
- Verify failed rebuilds or setting writes roll back the entire operation
- Verify moving the slider leaves existing pages unchanged
- Verify both HTMX and JavaScript-disabled submissions include the selected density
- Run make ci and visually check the control and dedicated-photo pages

## Future layout-aware pagination

Once the layout evaluator exists, reconsider the count-based baseline using
candidate page groups scored by event coherence, actual layout quality, and a
compactness preference. Evaluate bounded dynamic-programming pagination against
hierarchical partitioning rather than assuming recursion alone gives the best
result

Keep manual edits authoritative until an explicit rebuild, and keep favorite
photo allocation independent of ordinary-photo density
