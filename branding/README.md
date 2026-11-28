# Netflow Server house style

A dark-first, technical look for a network analysis tool, with a light theme as well.

| Element | Choice |
| --- | --- |
| Logo | `logo.svg`: a teal tile with a pulse line (traffic over time) |
| Headings | Space Grotesk 600–700 |
| Body text | Inter 400–600 |
| Accent | Teal `#2DD4BF` (dark) / `#0D9488` (light) |
| Background | Deep navy `#0A0F1C` (dark) / `#F5F7FB` (light) |
| Radius | 8–16 px, cards 14 px |
| Layout | All admin menus on the left, content on the right |

Protocol colours (connection map, charts) differ in lightness as well as hue, so they stay readable for colour-blind users: HTTPS/QUIC teal, DNS blue, SSH amber, NTP violet, SMB pink, HTTP grey, other yellow.

All tokens are in `tokens.json`; the web UI uses them as CSS variables in `web/src/styles.css`.
