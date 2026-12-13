# E-Book & Comic Readers (OPDS 1.2)

`silo` exposes an Atom XML **OPDS 1.2 Acquisition Feed** out of the box at `/list/opds/` for `.epub`, `.pdf`, `.cbz`, `.cbr`, `.mobi`, and `.azw3` files — no extra flags required.

## Connecting E-Readers

- **KOReader** (Kindle / Kobo / Boox / Android): *OPDS Catalog → Add Catalog* → `http://<host>:8000/list/opds/`
- **Panels** or **Chunky** (iPad/iOS comics): Add OPDS Server → `http://<host>:8000/list/opds/?dirs=Comics`
- **Thorium Reader** (Desktop) or **Cantook / Aldiko**: Add OPDS feed `http://<host>:8000/list/opds/`

Because `/list/opds/` uses the unified query engine, any folder or search filter (`?dirs=SciFi&q=dune&orderby=name`) works directly as a dedicated OPDS catalog URL.
