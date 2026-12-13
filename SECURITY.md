# Security Policy

## Supported Versions

Security fixes are released on the latest `vX.Y.Z` version of `silo`.

| Version | Supported |
| :--- | :--- |
| Latest release | Yes |
| Older releases | No |

## Reporting a Vulnerability

Please **do not** open a public GitHub issue for security vulnerabilities.

Instead, report vulnerabilities privately via GitHub's **Report a vulnerability** button under the [Security Advisories tab](https://github.com/Attumm/silo/security/advisories/new), including steps to reproduce and affected flags/endpoints.

## Hardening Defaults in `silo`

- **Opaque Key Allowlist**: HTTP paths are never concatenated onto OS filesystem paths; requests resolve strictly against known `Snapshot` keys in user-space RAM.
- **Zero-Syscall Metadata Shield**: Metadata, search, browse, `HEAD`, and `404` paths never invoke host filesystem syscalls.
- **Opt-In Protocol Surfaces**: `-dlna`, `-subsonic`, `-webdav`, `-s3-api`, `-remux`, `-probe`, and `-inbox` all default to `false`.
- **Content Sandboxing**: Active file types served from `/content/` carry `X-Content-Type-Options: nosniff` and `Content-Security-Policy: sandbox`, and `?as=` overrides allow only passive media MIME types.
