# VLC, mpv, Subtitles & Container Remuxing

## VLC XSPF & M3U8 Playlists

- **Hierarchical VLC XSPF Playlist** (renders collapsible folder trees in VLC's sidebar and auto-attaches paired `.srt`/`.vtt` subtitles via `<vlc:option>sub-file=...</vlc:option>`):
  ```bash
  vlc "http://127.0.0.1:8000/list/xspf/?type=video"
  ```
- **Single-Item VLC Launcher**: `GET /vlc/<encoded-key>`
- **Extended M3U8 Playlist** (`mpv`, `IINA`, IPTV players):
  ```bash
  mpv "http://127.0.0.1:8000/list/m3u/?dirs=Movies&orderby=name"
  ```

## On-the-Fly `.srt` → `WebVTT` & Browser Container Remuxing

- **Automatic Browser Subtitles**: When `Movie.mp4` and `Movie.srt` sit in the same directory, `Snapshot` pairs them at sync time and exposes `SubtitleURL: "/vtt/%2F...%2FMovie.srt"`, converting `.srt` timestamps to `WEBVTT` on the fly.
- **Zero-Transcode `ffmpeg` Container Remuxing (`-remux=true`)**: Streams `.mkv` / `.avi` / non-faststart `.mp4` files into fragmented MP4 (`-c:v copy -c:a aac -movflags frag_keyframe+empty_moov+default_base_moof`) at `/remux/<encoded-key>` so Chrome and Safari play H.264 `.mkv` files at near-zero CPU cost.
