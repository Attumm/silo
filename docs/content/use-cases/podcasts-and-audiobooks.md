---
title: "Turn Any Folder Into a Private Podcast or Audiobook Feed"
linkTitle: "Podcasts & Audiobooks"
description: "Subscribe to any audiobook, lecture, or voice-memo folder in Apple Podcasts, Pocket Casts, Overcast, or AntennaPod."
weight: 3
badge: "Podcasts & Audiobooks"
---

Every folder or search filter in `silo` is **automatically** available as a valid **Podcast / Media RSS 2.0** feed at `/list/rss/` — no extra CLI flags required.

Why this is great for audiobooks, courses, and DJ mixes: **your podcast app tracks your exact playback timestamp, chapter speed, and offline episode downloads** on your phone without `silo` needing a user database.

## Start `silo`

```bash
silo -base "$HOME/Audio" -host 0.0.0.0:8000 -readonly=true
```

## Ready-to-Use Podcast Feed URLs

Copy any of these URLs into **"Add a Show by URL"** (Apple Podcasts), **"Add Podcast → By RSS URL"** (AntennaPod / Pocket Casts / Overcast):

| Use Case | Podcast RSS URL to Paste |
| :--- | :--- |
| **A single multi-chapter audiobook** *(sorted chapter 1 → N)* | `http://<ip>:8000/list/rss/?dirs=Audiobooks&dirs=Dune&orderby=name` |
| **A folder of downloaded podcast episodes** *(newest first)* | `http://<ip>:8000/list/rss/?dirs=Podcasts&type=audio&orderby=date` |
| **University lectures (video podcast feed)** | `http://<ip>:8000/list/rss/?dirs=Lectures&type=video&orderby=name` |
| **Keyword-filtered custom feed** *(e.g. only files matching `history`)* | `http://<ip>:8000/list/rss/?type=audio&q=history&orderby=date` |

> **Tip:** In the `/modern/` Web UI (`http://<ip>:8000/modern/`), navigate into any folder and click **Connect / Feeds** to copy that exact folder's scoped **Podcast RSS 2.0** URL in one click.
