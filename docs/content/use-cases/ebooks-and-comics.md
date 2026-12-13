---
title: "Personal E-Book, PDF & Comic Library (OPDS 1.2)"
linkTitle: "E-Books & Comics (OPDS)"
description: "Browse and download .epub, .pdf, .cbz, and .cbr books straight into KOReader, Panels, Chunky, and Thorium."
weight: 4
badge: "E-Readers & iPad"
---

`silo` serves an **OPDS 1.2 Atom Acquisition Catalog** out of the box at `/list/opds/` — letting e-ink readers and tablet comic readers browse and download `.epub`, `.pdf`, `.cbz`, `.cbr`, `.mobi`, and `.azw3` files directly over Wi-Fi without running a heavy Calibre-Web stack.

## Start `silo`

```bash
silo -base "$HOME/Library" -host 0.0.0.0:8000 -readonly=true
```

## Connecting Popular Readers

### KOReader (Kindle, Kobo, Boox, Remarkable, Android)
1. Open the top menu → **Search → OPDS catalog**.
2. Tap **+** (*Add catalog*) and enter:
   - **Catalog name**: `Silo Library`
   - **URL**: `http://<ip>:8000/list/opds/`

### Panels or Chunky (iPad / iPhone Comic Readers)
Add an **OPDS Server** pointing directly to your comics subfolder:
```text
http://<ip>:8000/list/opds/?dirs=Comics&orderby=name
```

### Thorium Reader (macOS / Windows / Linux Desktop)
Go to **Catalogs → Add an OPDS feed** → `http://127.0.0.1:8000/list/opds/`.

## Custom Shelf Feeds

Because `/list/opds/` accepts all standard `silo` filters, you can bookmark separate OPDS catalogs per shelf or topic:

- **Sci-Fi shelf**: `http://<ip>:8000/list/opds/?dirs=Books&dirs=SciFi&orderby=name`
- **Newest papers/PDFs**: `http://<ip>:8000/list/opds/?q=.pdf&orderby=date`
