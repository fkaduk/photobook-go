# CEWE reference fixtures

- `CEWE-content.idml` and `CEWE-cover.idml` are the reference output for the 30-page large-square hardcover on premium matte photo paper (`ALB100`, `fotopaper-matte`). The content IDML is a single-page template, not the finished 30-page book.
- `tc_config.xml`, `tc_fotobook.xml`, and the two `Templates/*.fbb` input templates are unmodified files from `tc_data/` in `tc_init.zip`, which is embedded in `CEWE_FOTOBUCH_Template_Generator.jar` in the Windows installer. Only the two templates used by this selection are included.
- `CEWE_FOTOBUCH_v3.0.joboptions` matches the copy in the generator's `tc_data/JobOptions/`. The tests use its document-bleed setting to check the exported PDF canvas. They do not verify separate PDF trim and bleed boxes, color profiles, or full PDF/X compliance.
- `installer/` preserves the original installer and its ZIP wrapper for provenance. Tests neither execute the installer nor need it to extract fixtures.

The preset comparison needs only Go. The rendered PDF comparison also requires `typst` and `pdfinfo` (Poppler).
