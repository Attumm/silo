# Podcast & Audiobook Apps (RSS 2.0)

Any folder or query in `silo` is automatically available as a valid **Podcast / Media RSS 2.0** feed with `<enclosure url="..." length="..." type="..." />` at `/list/rss/`.

## Example Feed URLs

- **All audio files (newest first)**: `http://<host>:8000/list/rss/?type=audio&orderby=date`
- **Specific audiobook folder (track order)**: `http://<host>:8000/list/rss/?dirs=Audiobooks&dirs=Dune&orderby=name`
- **Video podcast feed**: `http://<host>:8000/list/rss/?type=video&dirs=Lectures`

## Compatible Apps

Paste the `/list/rss/...` URL into *Add by URL* in **Apple Podcasts**, **AntennaPod**, **Pocket Casts**, **Overcast**, or **NetNewsWire**. Listening progress and playback speed are tracked natively by your podcast app with zero server database state.
