# Photobook Go

A photobook builder with
EXIF-aware import,
automatic page assignment,
selectable layouts,
print preflight
and
Typst-based PDF export.

## Development

Requirements:

- Go with CGO support
- Typst
- Node.js 22 or newer
- sqruff for SQLite schema formatting and linting

Check the Makefile for common development operations.

## Later

- there is no mechanism for auto formatting the html files, add it
- Add a warning if a photo has no exif date
- Add a warning if a photo has no location
- Add a warning for low resolution (to define)

### HEIC support

- Make HEIC upload possible from import through thumbnail generation and PDF export
- Prototype the pure-Go `gen2brain/h265/heic` decoder first and evaluate its performance, image quality and color handling
- Consider `gen2brain/heic` with its embedded WASM decoder as the fallback without system dependencies
- Consider native libheif or a bundled `heif-dec` sidecar when broader format or color support outweighs deployment complexity
- If bundling a converter, ship one build per OS and architecture with its runtime libraries, licenses and version updates; prefer a sidecar or container over runtime extraction
- Test representative phone images including orientation, mirroring, tiling, 10-bit color, Display-P3 or HDR, EXIF dates and GPS metadata
- Preserve original uploads, apply orientation exactly once and use the same decoding behavior for thumbnails and full-resolution PDF output

## Nice to have

- Come up with a mechanism so that if there is a thin photo, it is assigned with 2 square ones so it makes a fitting page
- make it possible to add date for a photo manually
- make it possible to also move spreads and pages during assign
