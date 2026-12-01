# Reference typography preview

The user requested the typography shown at https://www.packyapi.ai/.
The following public assets were inspected and copied without modification on
2026-11-25. They are served locally so the interface does not depend on the
reference site's availability.

| Original asset | CSS weight | Embedded font name |
| --- | --- | --- |
| https://www.packyapi.ai/06fe80d45fc12f7f-s.p.woff2 | 400 | Anthropic Serif Text Light Italic |
| https://www.packyapi.ai/0cd27f4e808e3c8d-s.p.woff2 | 600 | Anthropic Sans Text Light |

Reference declaration: `CustomFont, PingFang SC, Microsoft YaHei, Helvetica Neue,
Arial, Helvetica, sans-serif`. The local CSS alias is `Gangl Reference`; the
embedded font data and names are unchanged. These are distinct from the older
OFL-licensed Noto Sans SC and Manrope assets in the parent directory.

The weight-400 face is italic serif even though the reference declares
`font-style: normal`; this mapping is intentional for matching that site's
actual rendering. Chinese uses the platform's PingFang SC or Microsoft YaHei.
The existing local Noto subset remains a final Chinese fallback on Linux.
Code blocks continue to use a monospace font.
