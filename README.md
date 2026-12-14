<p align="center">
  <img src="/doc/screenshot.png?raw=true" alt="WhatsCLI Screenshot" width="700">
</p>

<h1 align="center">WhatsCLI</h1>

<p align="center">
  <strong>A keyboard-driven WhatsApp client for your terminal, written in Go</strong>
</p>

<p align="center">
  <a href="https://github.com/kumar-shivang/whatscli-extended/actions/workflows/ci.yml"><img src="https://github.com/kumar-shivang/whatscli-extended/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/kumar-shivang/whatscli-extended/releases/latest"><img src="https://img.shields.io/github/v/release/kumar-shivang/whatscli-extended?color=blue" alt="Latest Release"></a>
  <a href="https://goreportcard.com/report/github.com/kumar-shivang/whatscli-extended"><img src="https://goreportcard.com/badge/github.com/kumar-shivang/whatscli-extended" alt="Go Report Card"></a>
</p>

<p align="center">
  Read and send WhatsApp messages from a terminal, with no browser. Connects as a linked device through <a href="https://github.com/tulir/whatsmeow">whatsmeow</a> and draws its interface with <a href="https://github.com/rivo/tview">tview</a>.
</p>

_Last updated: 2026-11-23T10:02:35+00:00 (emoji picker: Flags tab removed)_

---

## Table of Contents

- [Overview](#overview)
- [Features](#features)
- [Architecture](#architecture)
- [Tech Stack](#tech-stack)
- [Installation](#installation)
- [Configuration](#configuration)
- [Usage](#usage)
- [Notifications](#notifications)
- [Emoji picker](#emoji-picker)
- [Command Reference](#command-reference)
- [Key Bindings](#key-bindings)
- [Project Structure](#project-structure)
- [Testing](#testing)
- [Deployment and Releases](#deployment-and-releases)
- [Security](#security)
- [Roadmap](#roadmap)
- [Documentation Map and Agent Notes](#documentation-map-and-agent-notes)
- [Contributing](#contributing)
- [License](#license)
- [Acknowledgements](#acknowledgements)

---

## Overview

WhatsCLI links to your WhatsApp account the same way WhatsApp Web does (QR scan, then it reconnects on its own) and gives you chats, groups, media, search and message history in a terminal. It is for developers, administrators and keyboard users who want WhatsApp without a browser or desktop app.

> **Fork notice.** This repository is an independent fork of [normen/whatscli](https://github.com/normen/whatscli). Upstream is semi-dormant (last push 2026-08-08, v1.1.6). Fixes are ported selectively, never merged wholesale.

### Caveats

- A personal client, not an automation framework: there is no scripting or bot API.
- WhatsApp does not endorse third-party clients; a protocol change can break features until whatsmeow is updated.
- No automated test talks to WhatsApp. Media, revoke, backlog and `@lid` behaviour is covered by unit tests with fakes and by a manual live-account checklist ([TESTING.md](TESTING.md)); its runs are recorded in TESTING.md Table T3 (the latest, on the `v1.6.0-rc1` candidate, covered part of it).
- Messages and your linked-device session are stored unencrypted on disk (see [Security](#security)).

---

## Features

**Table F1: Features**

| Category | Capabilities |
|---|---|
| Messaging | Send text, images, video, audio and documents. Receive text, images, video, audio, documents, stickers, contacts, locations and reactions (shown as message content) |
| Media | Download (`d`), download and open (`o`), show images in the terminal (`s`), open the first link (`u`). Media you send is stored and can be downloaded again. A repeat download reuses the file saved before; temp files left by a download cut short by quitting are removed at the next start |
| Safety on media | Only images, video, audio, PDF and plain text are opened automatically; other types are saved and the path is printed. Sender file names are sanitised and confined to the download folder |
| Delete for everyone | `r` or `/revoke` on your own messages; deletions from your phone, a contact or a group admin update the local copy (checked, see [Security](#security)) |
| Delete for me | "Delete for me" done on your phone while WhatsCLI is linked removes the message here too and updates the chat preview |
| History | A chat opens with its newest 200 messages; `/more` shows 200 older ones from local storage; `/backlog` asks your phone for older messages of the open chat |
| Search | `/search` over messages, `/search-contact` over contacts |
| Groups | Create, rename, leave, add, remove, promote, demote, sync metadata |
| Persistence | SQLite with WAL; chats and messages survive restarts |
| Connectivity | Auto-reconnect with exponential backoff (2 s to 30 s, up to 5 attempts); manual `/connect`, `/disconnect` |
| Identity | Chats that WhatsApp addresses by `@lid` are stored under the phone-number chat when the mapping is known |
| Notifications | On by default for new configs. Pop-up and sound that follow terminal focus, one per chat per `notification_timeout`, group titles `Sender · Group`, mutes follow WhatsApp (see [Notifications](#notifications)) |
| Emoji picker | `Ctrl+t` or `/emoji`: category tabs with a Recent tab, search by name, grid adds emoji at the cursor; no skin tones (see [Emoji picker](#emoji-picker)) |
| QR login | ANSI QR code with full quiet zone, countdown and refresh |
| Customisation | INI file for colours, key bindings, sidebar width, download and preview paths, image viewer command |
| Clipboard | Copy and paste user IDs for group commands; a missing clipboard backend shows an error instead of crashing |

---

## Architecture

Two packages with a clean boundary: the TUI in the root package and everything WhatsApp-related in `messages/`.

```
 main package (tview)  --Command on CommandChannel-->  messages: SessionManager.runManager()
   AppContext, UiHandler  <--UiMessageHandler (23 methods)--   eventHandler, history_sync, commandRegistry,
                                                              MessageDatabase (SQLite)  -->  whatsmeow  -->  WhatsApp
```

All persistence goes through `MessageDatabase`; the WhatsApp session is kept separately by whatsmeow. Full design, concurrency model, storage schema and JID handling: [ARCHITECTURE.md](ARCHITECTURE.md).

---

## Tech Stack

**Table T1: Stack**

| Component | Technology |
|---|---|
| Language | Go (directive 1.26.0, toolchain go1.27.3), CGO required |
| WhatsApp protocol | [whatsmeow](https://github.com/tulir/whatsmeow) (multi-device) |
| Terminal UI | [tview](https://github.com/rivo/tview), [tcell](https://github.com/gdamore/tcell) |
| Database | SQLite via [go-sqlite3](https://github.com/mattn/go-sqlite3) |
| QR code | [go-qrcode](https://github.com/skip2/go-qrcode) with an ANSI renderer |
| Config | INI via [go-ini](https://github.com/go-ini/ini), paths via [xdg](https://github.com/adrg/xdg) |
| Notifications | [beeep](https://github.com/gen2brain/beeep) |
| Clipboard | [clipboard](https://github.com/atotto/clipboard) |
| Key bindings | [cbind](https://codeberg.org/tslocum/cbind) |
| System opener | Built in (`ui_opener.go`): `xdg-open` on Linux, `open` on macOS, `rundll32 url.dll,FileProtocolHandler` on Windows, no shell |
| CI and release | GitHub Actions with actions pinned to commit SHAs (Dependabot, weekly); Go 1.26 and 1.27 test matrix; tag-driven release |

---

## Installation

### Quick install (Linux, macOS, Windows)

```bash
curl -fsSL https://raw.githubusercontent.com/kumar-shivang/whatscli-extended/master/install.sh | bash
```

On Windows (PowerShell): `irm https://raw.githubusercontent.com/kumar-shivang/whatscli-extended/master/install.ps1 | iex` installs to `%LOCALAPPDATA%\whatscli` and adds it to your user PATH.

Installs the latest release of this fork for your OS and CPU (amd64 or arm64), checks its SHA-256 and puts `whatscli` in `/usr/local/bin` (or `~/.local/bin` if that is not writable). `WHATSCLI_VERSION=v1.7.3` picks a version and `INSTALL_DIR=...` the target. Inside the app, `/update` installs the newest release over the running binary and exits. Every merge to `master` is tagged `v1.7.N` and released automatically (`.github/workflows/auto-release.yml`).

### Prebuilt binaries

Each release on [GitHub Releases](https://github.com/kumar-shivang/whatscli-extended/releases) has:

**Table I1: Release assets (names from `.github/workflows/release.yml`; `<tag>` is for example `v1.7.1`)**

| Platform | Asset | Contains |
|---|---|---|
| Linux x86_64 | `whatscli-<tag>-linux-amd64.tar.gz` | `whatscli` |
| Linux arm64 | `whatscli-<tag>-linux-arm64.tar.gz` | `whatscli` |
| macOS Intel | `whatscli-<tag>-darwin-amd64.tar.gz` | `whatscli` |
| macOS Apple Silicon | `whatscli-<tag>-darwin-arm64.tar.gz` | `whatscli` |
| Windows x86_64 | `whatscli-<tag>-windows-amd64.zip` | `whatscli.exe` |
| Checksums | `whatscli-<tag>-checksums.txt` | SHA256 of every archive |

Tags with a `-` (such as `v1.7.0-ks.1`) are pre-releases and never marked Latest. To install by hand, for example Linux x86_64:

```bash
tag=v1.7.1   # pick a release
gh release download "$tag" --repo kumar-shivang/whatscli-extended \
  --pattern "whatscli-$tag-linux-amd64.tar.gz" --pattern "whatscli-$tag-checksums.txt"
sha256sum -c --ignore-missing "whatscli-$tag-checksums.txt"
tar -xzf "whatscli-$tag-linux-amd64.tar.gz"      # extracts ./whatscli
./whatscli
```

Raspberry Pi (armv5) and Homebrew are not released. The macOS and Windows builds have not been run through the live-account checklist (TESTING.md Table T3).

### From source

```bash
git clone https://github.com/kumar-shivang/whatscli-extended.git
cd whatscli-extended
make build        # ./whatscli, version from git describe
make install      # into $(go env GOPATH)/bin, version from git describe
make run          # go run .
```

**Prerequisites:** Go 1.21 or newer with the default `GOTOOLCHAIN=auto`: `go.mod` asks for `go 1.26.0` and `toolchain go1.27.3`, so an older Go downloads go1.27.3 by itself. Go 1.26 also builds the code with `GOTOOLCHAIN=local` (CI tests 1.26 and 1.27). Plus gcc or clang; Linux: `sudo apt install gcc`.

### Optional helpers

- `jp2a` or another command for inline images (`show_command`).
- `xclip`, `xsel` or `wl-clipboard` for copy and paste on Linux.
- `xdg-utils` (`xdg-open`) for `open` and `url` on Linux.

### Debug mode

```bash
whatscli --debug     # verbose WhatsApp protocol logging
```

---

## Configuration

INI file, created with defaults on first run: `~/.config/whatscli/whatscli.config` (`/help` prints the exact path).

<details>
<summary><strong>[general]</strong></summary>

**Table C1: [general]**

| Key | Default | Description |
|---|---|---|
| `download_path` | `~/Downloads` | Where `d` saves attachments |
| `preview_path` | `~/Downloads` | Where `o` and `s` save files before opening or showing them |
| `cmd_prefix` | `/` | Prefix for slash commands |
| `show_command` | `jp2a --color` | Command that renders an image in the terminal |
| `enable_notifications` | `true` | Master switch for notifications (new configs; an existing file keeps its own value) |
| `use_terminal_bell` | `false` | Ring the terminal bell instead of playing the sound; the pop-up is still shown |
| `unread_in_title` | `true` | Show the total unread count (muted chats excluded) in the terminal window title, e.g. `(3) whatscli` |
| `notification_timeout` | `60` | Seconds between notifications for the same chat (0 turns the throttle off) |
| `play_sound` | `true` | Play a sound with a notification; `false` silences both the sound and the bell |
| `notification_sound` | empty | Path to your own sound file; empty uses the built-in sound |
| `backlog_msg_quantity` | `10` | Messages requested per `/backlog` (50 if not positive) |
| `upload_search_path` | `~` | Folder the file picker searches |
| `image_extensions` | `jpg,jpeg,png,webp` | Files `/sendimage` offers in the picker |
| `video_extensions` | `mp4,3gp,mov,mkv,webm` | Files `/sendvideo` offers in the picker |
| `audio_extensions` | `mp3,ogg,opus,m4a,aac,amr,wav` | Files `/sendaudio` offers in the picker |

</details>

<details>
<summary><strong>[keymap]</strong></summary>

**Table C2: [keymap]**

| Key | Default | Action |
|---|---|---|
| `switch_panels` | `Tab` | Cycle panels |
| `focus_messages` | `Ctrl+w` | Enter message selection |
| `focus_input` | `Ctrl+Space` | Focus input |
| `focus_chats` | `Ctrl+e` | Focus chat list |
| `Ctrl+f` | Find a chat by name |
| `find_chat` | `Ctrl+f` | Find a chat by name (`/select `) |
| `command_backlog` | `Ctrl+b` | `/backlog` |
| `command_read` | `Ctrl+n` | `/read` |
| `command_connect` | `Ctrl+r` | `/connect` |
| `command_quit` | `Ctrl+q` | Quit |
| `command_help` | `Ctrl+g` | Help window (`Ctrl+g`, `F1` and `/help` always work too) |
| `pick_file` | `Ctrl+o` | File picker: send files to the open chat |
| `emoji_picker` | `Ctrl+t` | Emoji picker: add emoji to the input line (the same key closes it) |
| `toggle_mouse` | `Ctrl+p` | Mouse on or off |
| `copyuser` | `Ctrl+c` | Copy user ID |
| `pasteuser` | `Ctrl+v` | Paste user ID |
| `message_download` | `d` | Download |
| `message_open` | `o` | Download and open |
| `message_show` | `s` | Show image |
| `message_url` | `u` | Open link |
| `message_info` | `i` | Chat info (the open chat or group) |
| `message_revoke` | `r` | Delete for everyone (own messages) |

</details>

<details>
<summary><strong>[ui]</strong> and <strong>[colors]</strong></summary>

**Table C3: [ui] and [colors]**

| Section | Key | Default |
|---|---|---|
| `[ui]` | `chat_sidebar_width` | `30` |
| `[colors]` | `background` | `black` |
| `[colors]` | `text` | `white` |
| `[colors]` | `forwarded_text` | `purple` |
| `[colors]` | `list_header` | `yellow` |
| `[colors]` | `list_contact` | `green` |
| `[colors]` | `list_group` | `blue` |
| `[colors]` | `chat_contact` | `green` |
| `[colors]` | `chat_me` | `blue` |
| `[colors]` | `borders` | `white` |
| `[colors]` | `input_background` | `blue` |
| `[colors]` | `input_text` | `white` |
| `[colors]` | `unread_count` | `yellow` |
| `[colors]` | `positive` | `green` |
| `[colors]` | `negative` | `red` |

`/colorlist` shows the available colour names.

</details>

---

## Usage

### First login

```bash
whatscli
```

A QR code appears in the terminal. On your phone: WhatsApp, Settings, Linked Devices, Link a Device, scan. If the QR does not fit, enlarge the window or shrink the font. After the first scan WhatsCLI reconnects by itself.

While no chat is open, the message pane shows a short welcome with the five things to know. The top bar shows the version and whether you are online on the left, and the main keys on the right: `Ctrl+g` Help, `Ctrl+f` Find chat, `/` Commands, `Ctrl+q` Quit. `Ctrl+g` opens a window listing every key and command; `F1` and `/help` do too, but some terminals (Xfce Terminal, for example) keep `F1` for their own manual.

### Moving around

- `Tab` cycles panels; select a chat with the arrow keys and Enter; type and press Enter to send. A chat opens at its latest message; scrolling up stays where you put it until you open another chat.
- Find a chat: press `Ctrl+f` (or type `/select `) and start typing part of a name or number. The drop-down lists up to 10 matching chats and groups, newest first; move with `Up`/`Down` and press `Enter` or `Tab` to open one. `/select <name>` followed by `Enter` opens the newest match directly.
- Type `/` on the input line to see the commands with a short description; keep typing to narrow the list (`/lo` shows `/login` and `/logout`), move with `Up` and `Down`, pick with `Tab` or `Enter`. Every command you enter is echoed in the message pane with its time, for example `(31-10-26 21:28:40) > /logout` (a command that redraws the chat, such as `/select`, replaces the echo with the chat).
- The Status box lists the WhatsApp Status updates (stories) of your contacts that arrived while WhatsCLI was linked, not your own status. History sync does not include them, so it stays empty until a contact posts one.
- `Ctrl+w` enters message selection; `Up` and `Down` (or `k` and `j`, `g`, `G`, `Ctrl+u`, `Ctrl+d`) move the highlight. With a message highlighted press `d`, `o`, `s`, `u`, `i` or `r`.
- `Ctrl+p` toggles mouse support (off lets the terminal select text). With the mouse on, click a chat to open it, use the wheel to scroll, and click or drag the scroll bar (a thick line on the right border of a panel whose content is longer than the panel).
- When someone edits a message (or you edit yours on the phone), the new text replaces the old one, marked `(edited)`.
- Message senders show the name saved in your phone's contacts, else their phone number (`+91...`). A sender whose phone number WhatsApp keeps private shows their WhatsApp name as `~Name`.
- In the chat lists, the right column shows the unread count, if any, and the time of the last message; long names are shortened to keep it visible.

### Working with attachments

```text
Ctrl+w, highlight a PDF, press d   ->  [ -> /home/you/Downloads/report.pdf ]
highlight a photo, press s         ->  rendered by show_command (images only)
highlight an .exe, press o         ->  Saved but not opened: .exe files can run code or macros; only images,
                                       video, audio, PDF and plain text are opened automatically. ...
```

If a different file already has the same name, the new one is saved as `name_<message-id>.ext`. Messages stored before the upgrade have no download data and report "this is not a downloadable message".

### Sending media

```bash
/sendimage /path/to/photo.jpg
/sendvideo /path/to/clip.mp4
/sendaudio /path/to/voice.ogg
/upload /path/to/document.pdf
```

Leave out the path to pick the file instead. `/sendimage`, `/sendvideo`, `/sendaudio` and `/upload` typed without a path (the drop-down says `Enter  search files with fzf`), or `Ctrl+o` from anywhere, open an fzf finder over the files under `upload_search_path` (your home folder by default). It narrows as you type; `Tab` and `Shift+Tab` mark several files, `Enter` sends them, `Esc` goes back without sending.

- `/sendimage`, `/sendvideo` and `/sendaudio` list only files with the extensions in `image_extensions`, `video_extensions` and `audio_extensions`. `/upload` and `Ctrl+o` list every file; `Ctrl+o` sends each one as what it is (image, video, audio, else document).
- Hidden files and anything matched by `.gitignore` or `.ignore` are skipped, as ripgrep does. fzf is built in; nothing extra needs installing. Your `FZF_DEFAULT_OPTS` colours and keys apply.
- Each file is sent to the chat that was open when the finder opened, even if you switch chats while files upload.
- Windows: under mintty (Git Bash) 3.4.5 or later without `MSYS=enable_pcon`, fzf restarts the program through winpty; use Windows Terminal there.

### Older messages

```text
/more      older messages already in local storage
/backlog   ask the phone for older messages of this chat (about 5 s wait, refreshes when they arrive)
```

### Images in the terminal

```ini
# whatscli.config [general]
show_command = jp2a --color
```

---

## Notifications

New messages raise a desktop pop-up and a sound. They are on by default for new configs; set `enable_notifications = false` under `[general]` to turn them off. Settings are in Table C1 under [Configuration](#configuration).

**Table N2: What a new message does**

| Terminal state | Pop-up | Sound |
|---|---|---|
| Not focused (any chat, including the open one) | Yes | Yes |
| Focused | No | Yes |
| Does not report focus | Other chats only | Other chats only (the open chat stays silent) |

- Messages from you, messages older than 30 seconds (history sync), messages in muted chats, reactions, status updates (`status@broadcast`), broadcast lists and channels (newsletters) never notify. Only one-to-one chats and groups do.
- At most one notification per chat per `notification_timeout` seconds; a quiet chat is not throttled by a busy one.
- A group pop-up is titled `Sender · Group`; a one-to-one pop-up is titled with the sender. The body is the message text; a media message shows the tag the chat shows, such as `[IMAGE]`, or `[IMAGE] caption` when it has a caption (likewise `[VIDEO]`, `[VOICE NOTE] 5s`, `[DOCUMENT] name`).
- Sound: a short built-in sound, or the file in `notification_sound`. It is played with `pw-play`, `paplay` or `aplay` on Linux, `afplay` on macOS, and PowerShell on Windows. PowerShell (`Media.SoundPlayer`) and `aplay` play WAV files, not compressed formats such as MP3 or OGG, so use a WAV file for `notification_sound` with them. With no player, or with `use_terminal_bell = true`, the terminal bell rings instead. `play_sound = false` silences both. If the player fails, its error (with the end of its error output) is shown once.
- Mutes follow WhatsApp: a chat you muted on your phone is silent here, including mutes that arrive in a full sync after linking or reconnecting. `/mute` and `/unmute` change the mute on your phone as well. A muted chat shows the speaker-off symbol before its time in the chat list.
- Focus needs a terminal that reports focus changes. Under tmux add `set -g focus-events on` to `~/.tmux.conf`; without it tmux reports nothing and the third row of Table N2 applies.
- If pop-ups cannot be shown (for example no notification daemon is running), the first failure is reported once, with the hint to set `enable_notifications = false`; later failures are silent.
- The built-in sound (`messages/sound/notify.wav`) is generated by `tools/gen-notify-sound`; regenerate it with `go generate ./messages` from the repository root.

## Emoji picker

Press `Ctrl+t` (key `emoji_picker`) or enter `/emoji` to open the emoji picker over the main screen. It works like the one in WhatsApp:

- A row of tabs: Recent, Smileys and Emotion, People and Body, Animals and Nature, Food and Drink, Travel and Places, Activities, Objects, Symbols. Narrow terminals show shorter labels. `Tab` and `Shift+Tab` switch tab, or click one.
- A search line: type to search every category by the emoji's English name (the Unicode CLDR name, for example `thumbs up` or `pizza`); names that start with what you typed come first. `Backspace` edits the search.
- A grid that uses the width of the terminal (40 columns at least): arrow keys move (`Left` and `Right` go on to the previous or next row), `PgUp` and `PgDn` move a page, the mouse wheel scrolls. The name of the selected emoji is shown under the grid.
- `Enter` or a click adds the selected emoji to the input line at the cursor. The picker stays open, so you can add several in a row; each goes after the last one. Nothing is sent: close the picker and press `Enter` as usual. Drafts, editing (`edit>`) and replies are kept.
- `Esc` clears the search; with no search it closes the picker. `Ctrl+t` again, or a click outside the window, closes it too. The focus goes back to the input line.
- The Recent tab holds the last 24 emoji you picked, newest first. It is kept in `recent_emoji` in your state folder (`~/.local/state/whatscli/` on Linux); if that file cannot be read or written the picker works without it.

What is left out, on purpose: the Flags group (country and other flags), because terminals do not draw flags; skin tone variants (the default yellow look only), emoji made of several joined emoji (ZWJ sequences such as family or profession emoji) and keycaps, because terminals draw them with different widths and the grid would break. Each emoji takes 3 columns (the emoji, 2 columns wide, and a space); the few emoji that the bundled width tables do not measure as 2 columns wide (mostly the newest ones, which most terminal fonts cannot draw yet) are left out as well. Some terminals draw emoji that carry the emoji style marker (U+FE0F), such as the red heart, one column wide; the grid may then look uneven, but adding them still works. [Unverified] which terminals do this.

The emoji list comes from Unicode's [emoji-test.txt](https://unicode.org/Public/emoji/latest/emoji-test.txt), Emoji version 18.0 (fully-qualified entries only, without the Component and Flags groups). `emoji_data.go` is generated from it by `tools/gen-emoji-data`; to update it, download the file and run `go run ./tools/gen-emoji-data -o emoji_data.go /path/to/emoji-test.txt` from the repository root.

The `:name` suggestions on the input line (type `:` and two letters, for example `:smi`) work as before.

## Command Reference

Commands use the configurable prefix (default `/`). The `<msg-id>` commands are normally triggered by the keys above, which send the highlighted message's ID.

**Table CR1: Application and connection**

| Command | Description |
|---|---|
| `/help` | Help, key bindings, config path, version |
| `/connect` (alias of `/login`) | (Re)connect |
| `/disconnect` | Disconnect |
| `/logout` | Log out and delete session data |
| `/reset` | Delete the WhatsApp session database and the local message database |
| `/quit` or `/exit` | Exit |
| `/colorlist` | Show colour names |
| `/emoji` | Open the emoji picker |

**Table CR2: Chats and messages**

| Command | Description |
|---|---|
| `/select <name or chat-id>` | Open a chat; with a name, the drop-down lists matching chats and groups, newest first |
| `/send <chat-id> <text>` | Send text to a chat |
| `/more` | Show 200 older messages from local storage |
| `/backlog` | Request older messages from the phone |
| `/read` | Mark the chat as read |
| `/mute [30m\|8h\|1d\|1w]` | Mute the open chat here and on your phone; no duration mutes it always; the longest is 10 years |
| `/unmute` | Unmute the open chat here and on your phone |
| `/info` | Show chat or group info |
| `/download <msg-id>` | Save an attachment to `download_path` |
| `/open <msg-id>` | Save to `preview_path` and open (allowlisted types only) |
| `/show <msg-id>` | Save and render an image |
| `/url <msg-id>` | Open the first http or https link |
| `/revoke <msg-id>` | Delete your own message for everyone |
| `/search <keyword>` | Search messages |
| `/search-contact <name>` | Search contacts |

**Table CR3: Media**

| Command | Description |
|---|---|
| `/sendimage <path>` | Send an image; without a path, pick one with fzf |
| `/sendvideo <path>` | Send a video; without a path, pick one with fzf |
| `/sendaudio <path>` | Send audio; without a path, pick one with fzf |
| `/upload <path>` | Send a file as a document; without a path, pick one with fzf |
| `/sendfile <chat-id> <cmd> <path>` | Send a file to a given chat as `upload`, `sendimage`, `sendvideo` or `sendaudio` (the file picker uses it) |

**Table CR4: Groups**

| Command | Description |
|---|---|
| `/create <numbers> <subject>` | Create a group |
| `/subject <text>` | Change the subject |
| `/leave` | Leave the group |
| `/add <userid>` | Add a member |
| `/remove <userid>` | Remove a member |
| `/admin <userid>` (alias `/promote`) | Promote |
| `/removeadmin <userid>` (alias `/demote`) | Demote |
| `/sync-groups` | Sync group metadata |

---

## Key Bindings

Configurable under `[keymap]`.

**Table K1: Global keys**

| Key | Action |
|---|---|
| `Tab` | Switch panel |
| `Ctrl+w` | Message selection |
| `Ctrl+Space` | Focus input |
| `Ctrl+e` | Focus chat list |
| `Ctrl+b` | Backlog |
| `Ctrl+n` | Mark read |
| `Ctrl+r` | Reconnect |
| `Ctrl+q` | Quit |
| `Ctrl+g` or `F1` | Help window: every key and command (`Esc`, `Enter`, `q` or `Ctrl+g` closes) |
| `Ctrl+p` | Toggle mouse |
| `Ctrl+o` | File picker: pick files with fzf and send them to the open chat |
| `Ctrl+t` | Emoji picker (also `/emoji`); `Ctrl+t` again closes it |
| `Ctrl+c` / `Ctrl+v` | Copy and paste user ID |

### VS Code mode

VS Code's integrated terminal keeps most `Ctrl` keys for itself (`Ctrl+p` quick open, `Ctrl+e` go to file, `Ctrl+g` go to line, `Ctrl+b` sidebar, `Ctrl+n` new file, `Ctrl+q`, `Ctrl+o`, `Ctrl+t`, `F1`...). Start with `whatscli --vscode`, set `vscode_mode = true` under `[ui]`, or type `/vs-code-mode` (`on`, `off`, or no argument to toggle; this session only) to use `Alt` keys instead:

**Table K3: VS Code mode keys**

| Key | Action |
|---|---|
| `Alt+s` | Find a chat |
| `Alt+i` | Focus input |
| `Alt+c` | Focus chat list |
| `Alt+m` | Message selection |
| `Alt+u` | Backlog |
| `Alt+n` | Mark read |
| `Alt+r` | Reconnect |
| `Alt+h` | Help window |
| `Alt+o` | File picker |
| `Alt+e` | Emoji picker |
| `Alt+x` | Mouse on or off |
| `Alt+y` / `Alt+p` | Copy and paste user ID |
| `Alt+q` | Quit |

`Tab`, the message-mode letters and `/commands` are unchanged. Keys you changed in `[keymap]` are kept; only keys still at their default are replaced. On macOS set `"terminal.integrated.macOptionIsMeta": true` in VS Code so `Option` sends `Alt`. `Alt+b`, `Alt+f` and `Alt+d` are left alone because the input line uses them to move by word.

**Table K2: Keys with a message highlighted**

| Key | Action |
|---|---|
| `d` | Download |
| `o` | Download and open |
| `s` | Show image |
| `u` | Open link |
| `i` | Chat info |
| `r` | Revoke (own messages) |
| `k` `j` `g` `G` `Ctrl+u` `Ctrl+d` | Move the highlight |

---

## Project Structure

```
whatscli/
├── main.go, app_context.go          # entry point, shared UI state
├── ui_layout.go, ui_handler.go      # layout, UiMessageHandler implementation
├── ui_keybindings.go, ui_render.go, ui_helpers.go, ui_opener.go, ui_picker.go
├── ui_emoji.go, ui_emoji_picker.go, emoji_data.go  # :name suggestions, emoji picker, generated emoji list
├── ui_*_test.go
├── messages/                        # business logic (no TUI dependency)
│   ├── session_manager.go, connection.go, event_handler.go, history_sync.go, chat_state.go
│   ├── chat_view.go, delete_for_me.go, lid_merge.go, partfiles.go
│   ├── storage.go, priority_queue.go, messages.go, mock_ui_handler.go
│   ├── media.go, jid_norm.go, revoke_incoming.go, pathcheck.go
│   ├── cmd_registry.go and cmd_basic, cmd_connection, cmd_chat, cmd_group, cmd_media,
│   │   cmd_message, cmd_search .go
│   └── *_test.go
├── picker/                          # file picker: gitignore-aware walk fed to embedded fzf
├── config/                          # INI config, XDG paths
├── qrcode/                          # ANSI QR renderer
├── tools/gen-emoji-data, tools/gen-notify-sound  # generators for emoji_data.go and the built-in sound
├── doc/screenshot.png
├── docs/archive/                    # historic reviews (Feb 2026), unchanged
├── .github/workflows/ci.yml, release.yml; .github/dependabot.yml
├── .github/scripts/check-spdx.sh, previous-tag.sh, generate-aur-pkgbuilds.sh
├── Makefile, go.mod, go.sum, LICENSE, LICENSE-COMMERCIAL.md
└── AGENTS.md ARCHITECTURE.md CHANGELOG.md CONTRIBUTING.md
    ROADMAP.md SECURITY.md SKILLS.md TESTING.md (CLAUDE.md, GEMINI.md, .cursorrules point to AGENTS.md)
```

---

## Testing

```bash
make test    # go test -race ./...
make vet     # go vet ./...
```

187 top-level unit tests across the packages, using in-memory SQLite, a mock UI and fakes for downloads, LID mapping and group metadata. CI checks SPDX headers, then runs vet, build and `go test -race` on Go 1.26 and 1.27. Because nothing tests against real WhatsApp, a 26-step live-account checklist gates each release. Details: [TESTING.md](TESTING.md).

---

## Deployment and Releases

Releases are built by `.github/workflows/release.yml`. `release.sh` and the Homebrew update are gone.

1. Merge to `master` with CI green; run the live checklist ([TESTING.md](TESTING.md)).
2. Tag and push: `git tag vX.Y.Z && git push origin vX.Y.Z`.
3. The workflow validates the tag, builds natively with CGO (linux/amd64, linux/arm64, windows/amd64) with the version injected, packages archives, writes SHA256 checksums, and creates the GitHub release with notes from `git log` since the previous tag (`.github/scripts/previous-tag.sh`: the previous final tag for a final release, the previous tag of any kind for a release candidate). A tag with a `-` (for example `v1.6.0-rc1`) becomes a pre-release and is never marked Latest. It also generates AUR `PKGBUILD` and `.SRCINFO` as a workflow artifact (not published).
4. Re-run for an existing tag: Actions, Release, Run workflow, enter the tag.
5. Download a binary, run it, confirm the version in the top bar.

`make release` only prints the tagging command.

### Where your data lives

```
~/.config/whatscli/
├── whatscli.config     # settings
├── session.db          # WhatsApp linked-device session (whatsmeow)
└── session_meta.db     # chats and messages (WhatsCLI)
~/.local/state/whatscli/recent_emoji   # the emoji picker's Recent tab (XDG state folder)
```

---

## Security

Short version: incoming "delete for everyone" requests are checked before they change anything; `open` runs only a short list of safe file types; sender file names cannot escape the download folder; `/url` opens only http and https links. Your session and message history are stored unencrypted in `~/.config/whatscli`; keep it private. Threat notes and how to report a vulnerability: [SECURITY.md](SECURITY.md).

---

## Roadmap

The full backlog, with priorities and owner decisions, is in [ROADMAP.md](ROADMAP.md). Headlines:

- Shipped in v1.6.0: chat paging and `/more`, non-blocking `/info`, `show` and `/url`, Delete for me, repeat downloads reuse the saved file, part-file sweep, SHA-pinned CI.
- Shipped in v1.6.1: command drop-down on the input line, timestamped command echo, chats open at their latest message.
- Shipped in v1.6.2: scroll bars with click and drag, a chat list that no longer jumps when clicked and keeps times visible.
- Open: row 14, whether the phone answers `/backlog` in a chat whose own record is LID (needs an `@lid` chat on a live account).
- Release gate: the live-account checklist before every tag (row 15, recurring).
- Deferred: macOS, Raspberry Pi and Homebrew releases (row 8), Delete for me made while unlinked (row 35), security hardening rows 18, 19, 20 and 22.

---

## Documentation Map and Agent Notes

**Table D1: Documents**

| File | Purpose |
|---|---|
| [AGENTS.md](AGENTS.md) | Canonical contract for AI agents; `CLAUDE.md`, `GEMINI.md`, `.cursorrules` point to it |
| [ARCHITECTURE.md](ARCHITECTURE.md) | Components, data flow, storage, concurrency, JIDs |
| [ROADMAP.md](ROADMAP.md) | Everything not yet done |
| [CHANGELOG.md](CHANGELOG.md) | What shipped |
| [TESTING.md](TESTING.md) | Tests and the live checklist |
| [SECURITY.md](SECURITY.md) | Threats, controls, reporting |
| [CONTRIBUTING.md](CONTRIBUTING.md), [SKILLS.md](SKILLS.md) | How to contribute, patterns with code |
| [docs/archive/](docs/archive/) | February 2026 audit and review reports, kept unchanged for history |

Agents: read AGENTS.md first, keep these documents current in the same change as the code, and do not run against a real WhatsApp account.

---

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for adding a command, tests and style.

```bash
git checkout -b feature/my-change
make test && make vet      # both must pass
git commit -m "feat: describe the change"
# open a pull request against PalWorks/whatscli
```

---

## License

WhatsCLI is dual licensed (updated 2026-10-30T19:50:43+00:00):

- [GNU AGPL-3.0-only](LICENSE) for open source use.
- A paid commercial license for use without the AGPL obligations. See [LICENSE-COMMERCIAL.md](LICENSE-COMMERCIAL.md) or write to support@palworks.ai.

---

## Acknowledgements

- [whatsmeow](https://github.com/tulir/whatsmeow), the WhatsApp multi-device library.
- [tview](https://github.com/rivo/tview) and [tcell](https://github.com/gdamore/tcell), the terminal UI.
- [go-sqlite3](https://github.com/mattn/go-sqlite3), [beeep](https://github.com/gen2brain/beeep), [go-qrcode](https://github.com/skip2/go-qrcode), [cbind](https://codeberg.org/tslocum/cbind).
- [normen/whatscli](https://github.com/normen/whatscli), the original project this fork started from.
- Similar project with more features: [nchat](https://github.com/d99kris/nchat) (WhatsApp, Telegram and more).
