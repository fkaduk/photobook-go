# Split an individual book page

## Goal

Replace the traditional Add Page action with a per-page Split action that turns
one page into two consecutive pages, preserving every photo and its project
ownership

Status: implemented

## Agreed behavior

- Insert the second page immediately after the original
- Retain the original page ID for the first page and allocate a new ID for the second
- Increase the book page count by exactly one
- Shift subsequent page numbers without reordering their pages or photos
- Allow splitting pages containing any number of photos, including zero or one
- With one photo, keep it on the first page and create an empty second page
- With zero photos, produce two empty pages
- Favorites have no effect on a manual split
- Preserve favorite and Included choices
- Place a visible Split button beside the page's remove control
- Remove Add Page entirely, including its route, handler and model operation
- With no pages, users import included photos and enter Assign to generate the initial book

## Photo partitioning

Reuse the existing assignment algorithm's chronological ordering and event
boundary rules, but not its complete Auto Assign planner

Auto Assign can produce an arbitrary number of pages, uses the density setting,
and places favorites alone. A manual split must produce exactly two pages and
ignore favorite status and density

### Deterministic split selection

For two or more photos:

1. Read the original page's photos, capture times and optional GPS coordinates
2. Order them by capture time, with unknown dates last and photo ID as the stable tie-breaker
3. Examine the boundaries between neighboring photos using the existing event rules: different capture dates, gaps greater than three hours, or GPS jumps greater than 25 km when both neighboring dated photos have coordinates
4. If event boundaries exist, choose the one closest to the chronological midpoint
5. Otherwise split into balanced chronological halves
6. Resolve equally balanced choices by keeping the extra photo on the first page
7. Keep the first sequence on the original page and move the second sequence to the new page

Event-boundary preference may produce uneven page sizes when that avoids mixing
events. Both resulting pages must receive at least one photo when the original
contains two or more photos

Example without a natural event boundary:

```text
Original page: A, B, C, D, E

First page:  A, B, C
Second page: D, E
```

Missing metadata does not prevent splitting. No photo is copied, omitted,
deleted or returned to the unassigned tray

## Persistence and ownership

Add a SplitPage operation to the assignment model

Perform the entire operation in one transaction:

1. Verify that the requested page belongs to the requested project
2. Read its page number and current membership
3. Calculate the split using metadata only, without loading thumbnail blobs or original images
4. Shift subsequent page numbers to create a gap immediately after the original
5. Insert the new page into that gap
6. Move the selected assignments to the new page
7. Update the project's page count from the actual book-page rows
8. Commit

Use the same collision-safe, positive-number renumbering approach as page
removal: temporarily move affected numbers outside their original range before
assigning their final numbers

Keep subsequent page IDs stable. Preserve one-assignment-per-photo constraints
and project-scoped foreign keys. Any failure must roll back page creation,
renumbering, membership changes and the project count together

No new schema fields, triggers or migration machinery are required

## HTTP and UI

- Extend the existing page-action handler with the split action
- Use POST /projects/{id}/assign/pages/{pageID}/split
- Give the button an accessible label such as Split page 3
- Use native form submission as the JavaScript-disabled fallback
- Use HTMX to update the assignment overview and project-picker count
- Disable the submitting button while its request is in flight
- Use the existing inline error handling when splitting fails
- Let the overview recompute spread pairings after page numbering changes
- Preserve the saved density

Update the empty-book text to direct users to import included photos rather than
offering to add an empty page

## Interaction with automatic assignment

- Splitting is a manual edit and does not run Auto Assign
- Empty pages remain available during the current editing session
- Revisiting Assign preserves a split whenever any photo remains assigned
- If included photos exist but none are assigned, the agreed automatic-entry rule may rebuild the book and replace empty pages
- An explicit Auto Assign run replaces split pages and other manual adjustments in its normal fresh rebuild

The dedicated-page rule for favorite photos remains an Auto Assign behavior
only; it does not constrain manual splitting or later manual moves

## Remove the traditional Add Page feature

- Remove the toolbar button
- Remove POST /projects/{id}/assign/pages
- Remove the assignAddPage handler and AddPage model method
- Update tests that previously created or appended pages through Add Page
- Use splitting for user-facing page creation and focused fixtures where tests require setup-only empty pages

Do not add a replacement Create First Page action

## Verification

### Partitioning tests

- Balanced even and odd photo counts
- Chronological order and stable tie-breaking
- Event-boundary preference and equal-distance ties
- Missing capture dates and GPS metadata
- Favorite status and density do not influence the split
- Zero-photo and single-photo behavior

### Persistence tests

- Split the first, middle and last pages
- Consecutive numbering and stable IDs for unaffected pages
- Exactly one new page and no duplicate or lost assignments
- Correct project-picker count
- Cross-project and missing-page rejection
- Complete rollback on insertion, movement, renumbering or count-update failure
- Repeated splitting of empty and populated pages
- Saved density and photo flags remain unchanged

### Browser tests

- Split through the visible per-page control
- Verify photo distribution, new numbering and updated page count
- Verify empty-page and single-photo splits
- Verify persistence on revisit while assignments remain
- Verify native submission with JavaScript disabled
- Verify Add Page is absent
- Preserve existing drag, unassign, omission and explicit rebuild coverage

Run make fmt and make ci, then visually check single-page cards and spread
pairings before handing off the implementation

## Deferred work

Layout-aware partition scoring remains deferred until the layout evaluator is
implemented. This feature changes page membership only and introduces no
within-page photo-ordering controls or book-page reordering
