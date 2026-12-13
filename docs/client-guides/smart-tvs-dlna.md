# Smart TVs & UPnP Players (DLNA)

Enable the UPnP AV `MediaServer:1` (`ContentDirectory:1` + `ConnectionManager:1`) and SSDP multicast announcer (`239.255.255.250:1900`):

```bash
silo -base "$HOME/Movies" -host 0.0.0.0:8000 -dlna=true -dlna-name="Living Room Silo" -probe=true
```

## Supported Smart TVs & Clients

- **LG webOS**, **Samsung Tizen** (including `CaptionInfo.sec` / `CaptionInfoEx` external `.srt` subtitle headers), **Sony Bravia / Android TV**
- **VLC** (*Local Network → Universal Plug'n'Play*), **Infuse**, **Kodi**, **BubbleUPnP**
- Emits 32-bit `ui4` `<SystemUpdateID>`, UPnP SOAP Faults (`401`/`701`/`710`), `DLNA.ORG_PN` codec profiles, `<res duration="H:MM:SS.000" resolution="WxH">`, and `TimeSeekRange.dlna.org` + byte-range headers.

## Docker vs Native LAN Multicast Note

- **Linux Docker Host**: Use `--network host` (or `docker-compose.dlna.yml`) so UDP IGMP multicast (`239.255.255.250:1900`) crosses directly onto your physical LAN.
- **macOS**: Docker Desktop runs inside a Linux VM whose bridge NAT isolates Wi-Fi multicast from physical TVs. Run the native macOS `silo` binary directly (with `-external-url http://<your-mac-lan-ip>:8000` if multi-homed) when streaming to a physical Smart TV.
