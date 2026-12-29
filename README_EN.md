<div align="center">
  <img src="assets/icon.png" alt="AM Tagger Logo" width="96" />
  <h1>AM Tagger</h1>
  <p>A local Apple Music album metadata and lyrics tagger</p>

  <p>
    <a href="https://github.com/runoobjerry/AM_Tagger/releases"><img src="https://img.shields.io/badge/Version-v0.1.0-10B981?style=flat-square&logo=github&logoColor=white" alt="Version v0.1.0" /></a>
    <a href="LICENSE"><img src="https://img.shields.io/badge/License-AGPL--3.0-3B82F6?style=flat-square" alt="License AGPL-3.0" /></a>
    <img src="https://img.shields.io/badge/Platform-Windows%20x64%20%7C%20macOS%20ARM64-64748B?style=flat-square" alt="Platform Windows x64 | macOS ARM64" />
  </p>
  <p>
    <img src="https://img.shields.io/badge/Go-1.27.4-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.27.4" />
    <img src="https://img.shields.io/badge/MyGo-1.0.0--beta.18-FA243C?style=flat-square" alt="MyGo 1.0.0-beta.18" />
    <img src="https://img.shields.io/badge/go--mp4-1.8.0-8B5CF6?style=flat-square" alt="go-mp4 1.8.0" />
    <img src="https://img.shields.io/badge/CGO-Disabled-475569?style=flat-square" alt="CGO Disabled" />
  </p>

  <p>
    <a href="./README.md"><img alt="简体中文文档" src="https://img.shields.io/badge/简体中文-d9d9d9"></a>
    <a href="./README_EN.md"><img alt="README in English" src="https://img.shields.io/badge/English-d9d9d9"></a>
  </p>
</div>

---

Sections: [Screenshots](#screenshots) · [Features](#features) · [Compatibility](#compatibility) · [Quick Start](#quick-start) · [Subscription & Lyrics](#subscription--lyrics) · [Tags & Sample](#tags--sample) · [Development & Docs](#development--docs) · [License & Disclaimer](#license--disclaimer)

## Screenshots

| Dark Mode (Windows) | Light Mode (macOS) |
| --- | --- |
| ![AM Tagger Windows Dark](screenshots/am-tagger-dark-4k.png) | ![AM Tagger macOS Light](screenshots/am-tagger-macos-light-4k.png) |

## Features

- **Metadata & Credits**: Paste an Apple Music album link or numeric ID to scrape metadata—or click the sparkles button next to **Fetch metadata** to automatically match an album from local file tags—and choose the country/region and metadata language.
- **Lyrics Fetching & Export**: With a subscription token configured, supports embedding plain-text lyrics and exporting `.lrc` / `.ttml` files (including saving both formats at once), word-by-word or line-by-line timing, translation/transliteration lines, and script replacement.
- **Visual Matching & Renaming**: Drop `.m4a` / `.flac` files or folders to sort, drag to reorder, and toggle track slots. Includes a live read-only preview and template-based batch renaming with placeholders.
- **Native Cross-Platform UI**: Built as a native cross-platform desktop app with MyGo.

## Compatibility

| Item | Requirements / Support |
| --- | --- |
| Platforms | Windows 10+ (`windows/amd64`), macOS 13.0+ (`darwin/arm64`); `darwin/amd64` is checked statically only, and other architectures must be built from source |
| Audio Formats | `.m4a`, `.flac` |

> The current version only supports scraping full albums.

## Quick Start

### Download & Install

1. Download the release package for your platform from [GitHub Releases](https://github.com/runoobjerry/AM_Tagger/releases) (verify SHA-256 against `checksums.txt` in the same directory if desired).
2. **Windows** (`am-tagger-X.Y.Z-windows-amd64.zip`): Extract the ZIP to a regular writable folder and launch `AM Tagger.exe`.
3. **macOS** (`am-tagger-X.Y.Z-darwin-arm64.dmg`): Open the DMG, drag `AM Tagger.app` into **Applications**, and launch it from there.

> Release packages on all platforms are unsigned. If the OS warns about an unverified developer, verify the download source and checksum before allowing it to run.

### Basic Usage

1. **Fetch album metadata**: Paste an Apple Music album link or ID into the top input box, choose the **Region** and **Metadata language**, then click **Fetch metadata**; alternatively, import local audio files first and click the sparkles button next to **Fetch metadata** (*Match using local file metadata*) to resolve and auto-fill the album ID.
2. **Import local files**: Drag `.m4a` / `.flac` files or an album folder into the file list, or use the import buttons in the top-right corner of the list.
3. **Check track pairing**: Local files are paired slot-by-slot with album tracks in list order. Click any column header to sort or drag the handle on the left to reorder. Unchecking a row only skips writing that track.
4. **Configure options as needed**:
   - Click the icon next to the Write button to open **Write fields**, where you can toggle individual tags, **Embed lyrics**, or **Clear all existing tags before writing**.
   - Enable **Rename** and click its settings icon to edit the **Filename template**.
   - Enable **Download lyrics** and click its settings icon to configure export format, timeline mode, translation language, extra lines, and script replacement.
5. **Preview & write**: Confirm the target filenames, metadata, and lyrics in the **Preview** panel on the right, then click **Write** and confirm to start.

### Exiting, Data Directories & Upgrading

- Closing the window while writing triggers cancellation and waits for the current track to finish; remaining pending tracks are counted as skipped.

| Purpose | macOS | Windows |
| --- | --- | --- |
| Configuration & token | `~/Library/Application Support/AM Tagger/config.yaml` | `<app dir>\config.yaml` |
| Public token cache | `~/Library/Application Support/AM Tagger/.runtime/token_cache.json` | `<app dir>\.runtime\token_cache.json` |
| Runtime log | `~/Library/Application Support/AM Tagger/.runtime/logs/app.log` | `<app dir>\.runtime\logs\app.log` |

To upgrade, quit any running instance and replace the app or executable with the new version. See [Launcher & Logs](docs/LAUNCHER.md) for detailed setup, isolated runs, and troubleshooting.

## Subscription & Lyrics

To fetch **lyrics** (embedded lyrics, `.lrc`, and `.ttml` exports) and subscription storefront data, you need a valid Apple Music `media-user-token`.

1. Sign in to the [Apple Music web player](https://music.apple.com/) in your browser.
2. Open browser DevTools, locate the `media-user-token` cookie under `.music.apple.com`, and copy its value:

| Domain | Name | Value |
| --- | --- | --- |
| `.music.apple.com` | `media-user-token` | `<copy your token value>` |

3. Open **More settings → Token** in AM Tagger, paste the token, and click **Verify and save**. The verification result and account storefront are shown inline.

> **Privacy notice**: `media-user-token` is stored in plaintext inside your local `config.yaml`. Never attach your config file, real token, or private API responses when filing issues or sharing logs.

## Tags & Sample

### Supported Tags & Rules

| Category | Field Key | M4A | FLAC |
| --- | --- | --- | --- |
| Basic info | `title`, `artist`, `album`, `album_artist`, `composer`, `genre`, `date` | `©nam`, `©ART`, `©alb`, `aART`, `©wrt`, `©gen`, `©day` | `TITLE`, `ARTIST`, `ALBUM`, `ALBUMARTIST`, `COMPOSER`, `GENRE`, `DATE` |
| Track & disc | `track`, `disc` | `trkn`, `disk` (with totals) | `TRACKNUMBER`/`TRACKTOTAL`, `DISCNUMBER`/`DISCTOTAL` |
| Release & rights | `isrc`, `upc`, `label`, `copyright` | `ISRC`, `UPC`, `LABEL` (freeform), `cprt` | `ISRC`, `BARCODE`, `LABEL`, `COPYRIGHT` |
| Apple Music IDs | `itunes_ids` | `plID` (album), `cnID` (track), `atID` (artist) | `ITUNESALBUMID`, `ITUNESCATALOGID`, `ITUNESARTISTID` |
| Content rating | `advisory` | `rtng` (`1` Explicit / `2` Clean; omitted if unrated) | `ITUNESADVISORY` (same) |
| Artwork / lyrics / credits | `cover`, `lyrics`, `credits` | `covr`, `©lyr`, role freeform atoms | `PICTURE` block, `LYRICS`, role keys |

- **Multi-value & compatibility**: `artist`, `album_artist`, `composer`, and credits are split into multi-value tags by default (credits split on `,` or `&`). With M4A single-value mode enabled, the first three are joined with `", "`.
- **Credit mapping**: `Lyrics` and `Lyricist` merge into `LYRICIST`. Roles matching standard tag names are prefixed with `CREDIT `.
- **Sidecar files**: `Cover.jpg` is written once per output directory. Exported `.lrc` / `.ttml` files share the final audio filename.

### Rename Template Placeholders

Built-in presets: `{track:02d} - {title}`, `{disc}-{track:02d} {title}`, `{artist} - {title}`, `{title}`.

Available placeholders: `{title}`, `{artist}`, `{album}`, `{album_artist}`, `{track}`, `{track_total}`, `{disc}`, `{disc_total}`. Numeric placeholders support zero-padding such as `{track:02d}`. Missing text fields fall back to the corresponding existing tag value.

### Sample Tag Output

```text
TITLE               : Example Track
ARTIST              : Example Artist
ALBUM               : Example Album
ALBUMARTIST         : Example Artist
COMPOSER            : Example Composer
GENRE               : Pop
DATE                : 2024-05-20
TRACKNUMBER         : 3/10
DISCNUMBER          : 1/1
ISRC                : XXABC2400003
UPC                 : 0123456789012
LABEL               : Example Records
COPYRIGHT           : ℗ 2024 Example Records
ITUNESADVISORY      : 1
ITUNESALBUMID       : 1234567890
ITUNESCATALOGID     : 1234567893
ITUNESARTISTID      : 987654321
LYRICIST            : Example Lyricist
LYRICS              : (plain-text lyrics body)
PRODUCER            : Example Producer
MIXING ENGINEER     : Example Mixing Engineer
COVER               : Yes (embedded + Cover.jpg)
```

## Development & Docs

- For the full documentation index, see [Documentation Index](docs/README.md) (in Chinese).

## License & Disclaimer

This project is licensed under the [GNU AGPL v3](LICENSE). It is not officially affiliated with Apple; API availability and terms are governed by Apple. Keep your local `config.yaml` and `media-user-token` safe and never expose personal credentials.
