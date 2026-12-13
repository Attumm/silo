# Music Apps (OpenSubsonic)

Enable the OpenSubsonic / Subsonic `1.16.1` music server API at `/rest/*`:

```bash
silo -base "$HOME/Music" -host 0.0.0.0:8000 -subsonic=true -probe=true -readonly=true
```

## Tested Clients

- **Desktop**: **Supersonic**, **Feishin**, **Sublime Music**
- **iOS**: **Amperfy**, **play:Sub**, **Substreamer**
- **Android**: **Symfonium**, **Tempo**, **Ultrasonic**, **DSub**

## Connection & Authentication

- **Server URL**: `http://<host>:8000`
- **Open Instance (`-apikey` unset)**: Any username and password succeeds.
- **Protected Instance (`-apikey=<secret>`)**: Supports salted MD5 token auth (`t = md5(apikey + s)`), hex-encoded `p=enc:...`, plaintext `p`, OpenSubsonic `apiKey=<secret>`, and `X-API-Key` / `Authorization: Bearer`.
- **Tags & Cover Art**: Reads track/disc numbers, artist, album, year, genre, bitrate, duration, and embedded sidecar cover art (`getCoverArt`) from `.meta.json` / `.cover.jpg` (falling back cleanly to folder hierarchy and `01 - Title.mp3` filename prefixes when sidecars are absent).
