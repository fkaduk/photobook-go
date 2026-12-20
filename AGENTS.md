## General

- Keep AGENTS.md instructions concise and omit terminal periods
- Keep changes focused and separate unrelated cleanup from behavior changes
- Prefer direct code and small amounts of duplication over premature generalization
- Make state transitions, side effects, ownership, cleanup, external-format assumptions, and non-obvious decisions explicit in names or comments
- Comment intent and invariants without narrating obvious mechanics
- Handle errors explicitly, preserving causes and earlier failures, and explain intentionally ignored errors
- Test observable behavior and relevant failures and add regression tests for bug fixes when practical
- Keep important inputs and expected outcomes visible and hide only mechanical test setup
- Define test helpers before the tests that use them
- Whenever possible, use native html features, keep JS to a minimum
- Use Alex Edwards style of Go programming for web apps

## Go

- Optimize code for a human maintainer, favoring clarity and explicit behavior
- Always use descriptive domain names, conventional short names only in  very small scopes
- Follow idiomatic Go style including naming and formatting
- Name functions for their behavior, prefer verbs for actions and `newX` for constructors
- Add function documentation to all functions and methods except for obvious ones like `newX`
- Keep the main flow left-aligned and extract helpers only for meaningful operations or distinct responsibilities
- Define interfaces at the consumer only for a concrete substitution or testing need
- Keep call sites self-explanatory, especially for booleans and adjacent values of the same type
- Prefer the standard library and existing dependencies and justify additions

## Workflow

- Use Make targets for Go work
- Run `make check` before handing off code changes and report any checks not run
- Keep local and CI checks behind shared Make targets
- Ensure Make recipes propagate tool failures
- Fix violations rather than weakening checks and keep suppressions narrow and explained
