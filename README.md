# Storyboard Desk

A GoSX creative workspace for turning an idea into shots, takes and editable footage. Plan the story, keep reference images and alternative clips, generate selected takes, then export extra footage to shape in an editor.

GoSX and Go own the application, including browser interaction compiled from Go to WebAssembly. Windows opens a native WebView2 window; Mac and Linux open the GoSX browser workspace. Existing projects retain their format, media and approval/history records. Python and application JavaScript have been retired. Building and testing use Go; Node and npm are unnecessary.

## Start Storyboard Desk

### Try the isolated lab

On Mac, double-click **Start Storyboard Lab.command**. Each launch creates a fresh temporary workspace with an example storyboard and opens a local browser on a new port. The lab ignores the normal data folder and blocks provider calls and local drawing. It prints the temporary path in Terminal. Quit with Control-C. The OS can remove temporary files, so keep production work elsewhere.

To print the lab URL without opening a browser, run `"./Start Storyboard Lab.command" -no-open` in Terminal. Both lab launchers check the usual Homebrew folders in addition to the inherited PATH.

To keep an experiment, save your edits and open **Keep this project → Download project ZIP** in the lab banner. This verifies a copy of the saved board, its media and exports. Treat the unencrypted ZIP as private. Reopen it as another trial with Tools option **6**.

Try [Song auditions](docs/GETTING_STARTED.md#song-auditions-in-storyboard-lab) to compare two local recordings or Suno downloads on the same storyboard. You can adjust the intro, check lyric timings against cuts and download or reopen a cue sheet. Preview a new timed shot list, then create a separate lab board or download a reusable template. Listening and previewing happen in the browser. Choose **Include a WAV and cue times** to copy the chosen recording and markers into a new temporary project. The existing board keeps its saved song. Before generating music you can [try a tempo against your cuts](docs/GETTING_STARTED.md#try-a-tempo-before-generating-music), hear a click track and copy an instrumental brief for Suno.

The lab launcher builds its own executable under `build/lab` if missing. To rebuild after changing source, run

```sh
go -C gosx-host run ./cmd/client
go -C gosx-host build -trimpath -ldflags '-X main.labBuild=1' -o ../build/lab/storyboard-lab .
```

To build the Mac lab ZIP with both launchers and the offline guide, run `go -C gosx-host run ./cmd/package -lab -target darwin-arm64 -output-dir ../build/lab`. Use `darwin-amd64` for Intel. Extract the whole ZIP before launching. The package runs without a Go installation.

The sample images work offline. Local FFmpeg with libx264 adds two short clips. Try **Readiness** to find missing or short footage, then **Media Library** to pin and compare takes. **Preview impact** in a shot brief, project appearance, scene cut times or plan import leaves the draft unsaved and shows approvals, direction reviews, audio locks and clip lengths affected by the edit. See [using the new views and tools](docs/GETTING_STARTED.md#readiness-and-takes).

### Inspect or back up a workspace

On Mac, **Storyboard Desk Tools.command** opens a menu for read-only inspection, checkpoints, verification, comparison and restore. The folder picker expects the folder containing all projects. To try the new views on a saved project without making changes, choose **Inspect**. It can run beside a normal editor. Choose **11** to save one board, its media and its exports while the editor stays open. Only full workspace checkpoints require closing the editor.

For an editable trial of one saved project, choose **7** and enter the project number in Terminal. The original editor can stay open. The trial copies the saved board and its media folder. Later changes stay separate. For a full backup including exports and workspace records, use a checkpoint.

Choose **Review trial changes** in the lab banner to see changes to shots, clip ranges, starter approvals, scene audio locks and song coverage. **Download report** saves a text summary before the lab closes.

The same operations are available from the lab binary or the normal command-line build. Supply the source and destination explicitly. Replace `:pick` with a project ID to skip the interactive list.

```sh
./build/lab/storyboard-lab -inspect -data-dir /path/to/workspace
./build/lab/storyboard-lab -lab-project :pick -data-dir /path/to/workspace
./build/lab/storyboard-lab -lab-project :pick -data-dir /path/to/workspace -recover-media :local
./build/lab/storyboard-lab -lab-project :pick -data-dir /path/to/workspace -recover-media /backups/yesterday.zip
./build/lab/storyboard-lab -checkpoint /backups/today.zip -data-dir /path/to/workspace
./build/lab/storyboard-lab -checkpoint-project :pick -checkpoint /backups/one-project.zip -data-dir /path/to/workspace
./build/lab/storyboard-lab -verify-checkpoint /backups/today.zip
./build/lab/storyboard-lab -lab-checkpoint /backups/today.zip
./build/lab/storyboard-lab -compare-checkpoints /backups/yesterday.zip /backups/today.zip
./build/lab/storyboard-lab -restore-checkpoint /backups/today.zip -data-dir /new/location/restored-workspace
```

Full checkpoints contain the files in the data folder, including private project records, original and alternative takes, exports, scouting data and receipts. Runtime logs and ownership locks are excluded. Keep these unencrypted ZIPs private. The tool refuses symlinks and existing destinations. It checks SHA-256 hashes against the embedded inventory and verifies the extracted files. It also compares source files against project records and warns about unreadable boards, missing media and changed checksums. Existing damage remains in the copy. Credentials and files kept elsewhere need separate handling. Review packages contain only selected material and cannot replace a full checkpoint.

### Standard workspace

For a source checkout, install Go 1.26+ and build:

```sh
go -C gosx-host run ./cmd/package
```

Double-click **Start Storyboard Desk.bat** on Windows or **Start Storyboard Desk.command** on Mac. Linux can run `./build/gosx/storyboard-desk-go` or `sh 'Start Storyboard Desk.command'`. The launchers prefer the packaged executable, then a module-local binary, then `go run`. `STORYBOARD_GO_EXECUTABLE` selects an explicit built workspace. The older **Start Storyboard Desk Go** names are aliases.

Windows needs the installed Evergreen WebView2 Runtime and the packaged **WebView2Loader.dll** beside the executable. `-browser` selects browser mode on Windows. The standard Mac source launcher uses the browser. Use `-native` or the built app bundle for the Mac window. See the [Apple Silicon verification](docs/gosx-mac-verification.json) for tested builds.

To open existing work explicitly:

```sh
./build/gosx/storyboard-desk-go -data-dir /absolute/path/to/projects
# A new custom directory also needs -init-data-dir.
# -no-open prints the local URL without opening a window or browser.
```

Stop the existing app and back up the complete data directory before switching implementations. Local settings/environment overrides still work. The default port is 4492; `-port 0` selects a random loopback port. See the [workspace guide](docs/GOSX_PORT.md) and [Windows/default-launch verification](docs/gosx-windows-verification.json).

For inspection and silent video export, install FFmpeg/ffprobe with libx264 support and put them on PATH, or configure their paths. [FFmpeg's download page](https://ffmpeg.org/download.html) links platform builds. Existing Swift helpers remain an optional Mac route.

## Background startup

For an on-demand launcher such as Mini Meter, run `./build/gosx/storyboard-desk-go -background -no-open`. It returns JSON with `app`, `url`, `status` and, for a new server, `pid`. Repeated launches reuse only a Go workspace with the same data directory and port. Logs live in `runtime/server.log` inside that directory. Existing integrations that called `launch.py --background --no-open` should call the Go executable with `-background -no-open` instead. Foreground startup accepts `-ask-openrouter-key`; background sessions can inherit the server's environment key.

## First useful session

For the Christmas-song pilot on Mac, open **Start Christmas Song Pilot.command**. Each song's **Song planning** tab saves creator notes, conversations, cited research and the decisions you apply to its storyboard. Choose Claude or OpenAI for each task. Both draw on the song’s planning allowance and bill through your own API accounts. [Mac key setup and first planning task](docs/GETTING_STARTED.md#plan-a-song-on-mac)

The Go workspace starts empty. Create a project, edit its direction, import an image or clip, and compare takes. For a blank three-shot episode, import [the reusable project template](templates/storyboard-project-template.json).

For a dramatic scene, choose **Start audio-first drama**, or enable audio-first production in an existing project's **Scene audio** view.

1. Open the scene, press **Record**, allow microphone access, and perform against the lines shown. Press **Stop** to listen back and **Save take** to keep it. Capture and audio conversion run locally.
2. In **Voice takes through fal**, select your recording and a target voice. Edit the spoken lines for Eleven v3 and add directions such as `[whispers]`. **Get fal estimates** shows the cost for transforming the original and for synthesizing the text. Set the project allowance here, then generate either read. Use **Check / recover this existing job** to bring a queued result into the scene. Each take has its own receipt. **Save WAV** and file import are also available for externally produced performances.
3. Enter the scene second where the line starts and use **Play from cue** on each take. Set the shot cuts and choose **Lock this performance** on the delivery you want to animate. **Review sequence** plays it across the boards, including shots awaiting picture. Script and timing edits reopen the lock. The review package includes the master and each shot’s source range.

For a music video:

1. Create a project, enable **Music video**, and attach the original PCM WAV in **Music & lyrics**.
2. Import footage in the shot editor. **Media Library** lets you review it without choosing a final take.
3. In **Song sections**, create a verse/chorus or split a time range into working portions.
4. Collect alternative clips in a section's **Coverage bin**. Choose preferred source ranges and their order.
5. Choose **Preferred source ranges**, then **Export selects reel MP4**. Import that silent overlength reel into iMovie or another editor; split, trim and rearrange it against the original song.

The footage reel may be longer than its song section. That extra material is deliberate: SBD supplies options; you decide what survives the edit. It does not automatically synchronize, stretch or finish the music video.

**Compare cuts** screens two imported versions on one soundtrack or locked dialogue cue. Choose the source frames, mark the moments to check, and record a decision for that passage. Claude and Neon have separate review reservations and receipts. Open findings can follow the next comparison.

**Scouting library** keeps a found clip or still before a project exists. Save its source, the original frame range and what caught your eye. Copy a moment into a shot and use the library to see where you placed it.

In **Exports → Release masters**, record a version with its picture, audio, captions, thumbnail and credit artwork. SBD checks the files when packaging the release. You can attach the private or public upload URL later.

See [the first-session walkthrough](docs/GETTING_STARTED.md) for image/video generation and common questions.

## Studio workbench, shortcuts & screening-room theme

The GoSX workbench adds a resizable project sidebar, a dark screening-room theme, and platform-aware keyboard shortcuts (`Mod` is `Cmd` on macOS and `Ctrl` on Linux/Windows). Layout width, theme choice, and shortcuts drawer state persist in browser `localStorage` under the `storyboard:studio` namespace.

- **Resizable sidebar**: Drag the divider between the project sidebar and workspace (180–420 px, default 228 px), or focus the divider and use Arrow keys. Double-click or press `Backspace` to reset.
- **Screening-room theme**: Toggle dark viewing mode from the topbar button or `Mod+Shift+L`.
- **Keyboard shortcuts**:

| Shortcut | Action |
| --- | --- |
| `Mod+S` | Save the active shot brief, project direction, or 3D blocking scene (works while editing fields) |
| `Alt+1` – `Alt+6` | Jump to **Storyboard**, **Review sequence**, **Media Library**, **Generate**, **Music & lyrics**, or **Song sections** |
| `Alt+B` | Open **3D blocking** for the current shot |
| `Mod+Shift+L` | Toggle the **Screening-room** dark theme |
| `?` | Toggle the in-app **Studio keyboard shortcuts** drawer |

## 3D previs & Selena shaders

Select a shot on the storyboard and choose **Edit blocking** (or press `Alt+B`). Place actors in Plan view, set poses/arms/looks, and choose **Frame actors** to fit the posed cast in the project's landscape, square, or portrait frame while keeping your lens, pan, and tilt. Plan view displays actor floor nameplates (`TextAtlas`) and a front stage slate (`Text3D`) summarizing the active set, lens, camera move, and DOF.

- **Camera moves (End frame)**: Expand **Camera move (End frame)** and enable **Animate camera move over shot duration** (use **Copy start to end** to seed the end keyframe). End-frame position, pan, tilt, and lens drive a 6-axis Scene3D camera timeline bound to GoSX Motion (`shot-motion`). Play forward, reverse, pause, or scrub **Shot time** in Camera view to preview the move. Cinematography terms (dolly, truck, crane, pan, tilt, zoom) are included in generation prompts.
- **Optical 36 mm DOF & ACES tonemapping**: Expand **Optical 36 mm Depth of Field** and enable **Enable 36 mm DOF + ACES tonemap** to apply full-frame 36 mm blur and ACES filmic tonemapping in Camera view. Adjust focus distance (0.5–50 m) and aperture (`f/1.2`–`f/22`, default `f/2.8`), or click **Auto-focus on selected actor**. Live focus pulls patch post-FX parameters in place without rebuilding the pipeline.
- **Procedural set presets**: Choose from five stage looks — **Studio Cyc** (default), **Ranch Porch**, **City Street**, **Open Desert**, and **Night Stage** — backed by precompiled Selena PBR floor surfaces ([sets.sel](gosx-host/shaders/sets.sel)) with matched lighting, backdrop, and fog.
- **Custom Selena shaders**: Under **Edit blocking → Selena shader**, apply a shader to **Whole frame**, **Stage floor**, or **Actors**. Insert the sunset or storyboard-image examples, open a local `.sel` file, or write your own source using `context { time : float }` and `param storyboard : texture2d` texture bindings. Compilation diagnostics appear inline while keeping the last valid image. [Storyboard image shader](gosx-host/shaders/storyboard.sel) · [Sunset shader](gosx-host/shaders/sunset.sel)
- **Capture & headless PNG preview**: **Save blocking** stores the scene with the shot; **Capture camera poster** saves the current playhead frame to the board, and **Use poster as composition sketch** promotes it to a sketch take. For instant browserless renders (e.g. scripts or CI), request `GET /blocking/headless-preview?project=PROJECT_ID&shot=SHOT_ID` with optional `w`, `h` (64–1280 px) and `t` (seconds along the shot timeline); it returns a deterministic pure-Go CPU rasterized PNG with `X-Headless-Fidelity-OK` and `X-Headless-Diagnostics-Count` headers.

## 2D sketch pad & spatial beat board

- **Sketch pad (`?view=sketch`)**: An offline, cross-platform 2D composition canvas (960×540 for 16:9, 540×960 for 9:16, 720×720 for 1:1) working with mouse, trackpad, or stylus on Windows, macOS, and Linux.
  - **Tools & palette**: Ink brush (2–24 px), Eraser, Straight line, **Camera move** (blue directional arrow), and **Actor action** (terracotta directional arrow), with five studio swatches, Undo/Redo (`Ctrl/Cmd+Z`, `Ctrl/Cmd+Y`), and toggleable Rule-of-Thirds & Safe-Frame guides (hidden in saved PNGs).
  - **Onion-skin underlays**: Trace over the shot's 3D blocking poster, selected keyframe, selected sketch, or the previous shot with adjustable opacity (0–100%) and optional bake-in.
  - **Save as sketch take**: Saves a SHA-256 PNG take (up to 4 MiB) via `POST /sketch/save` and optionally selects it as the shot's active composition sketch (preserving already-approved finished images by default).
- **Spatial beat board & Oklab color script (`?view=canvas`)**: Visualizes every scene lane, shot card, and visual reference on a zoomable, pannable GoSX `CanvasBoard` (drag to pan, scroll to zoom, plus Zoom in/out, Fit board, Reset view, and an accessible HTML card index below). Automatically samples selected shot takes, blocking posters, and visual references in Oklab color space to render an episode color-script palette (up to 8 swatches) and per-shot sequence color arc.

## WAV loudness, waveform & animatic review

- **ITU-R BS.1770-4 loudness & SVG waveform timeline**: Attaching a PCM WAV soundtrack (8/16/24/32-bit int or 32-bit float, up to 128 MiB) in **Music & lyrics** computes integrated loudness (`LUFS`), peak (`dBFS`), and 4× oversampled true peak (`dBTP`) in pure Go, alongside a 240-bucket RMS/peak waveform envelope, rhythmic beat/transient markers (up to 64 onsets), and 3-band low/mid/high spectrum energy. **Music & lyrics** renders an interactive-ready SVG waveform HUD overlaid with song section bands, amber beat ticks, and dashed coral cue markers. The cached analysis is also available as JSON at `GET /music/waveform?project=PROJECT_ID`.
- **Scrubbable 24fps animatic review (`?view=review`)**: Review the selected sequence with a scrubbable timeline slider, `MM:SS.FF` 24fps timecode, playback speed controls (`0.5x`, `1x`, `1.5x`), Previous/Play-Pause/Next transport, and per-shot jump markers. Shots without a selected media take automatically fall back to their current 3D blocking study poster; true gaps stop playback cleanly without stretching source clips, while muted video clips play against the original PCM WAV song.

## Live rooms, hosted multi-collaborator site & Google OAuth

### In-app live rooms (single project, loopback)

Start an invite-only collaborative board directly from any project's **Live Room · Offline** card without closing Storyboard Desk (`POST /room/start` / `POST /room/stop`, up to 4 concurrent rooms; port `0` chooses an automatic loopback port). Host saves and collaborator edits stay mirrored in a GoSX CRDT document (`GET /room/crdt`, supporting incremental `?since=` history and `?snapshot=1`) and broadcast live over WebSocket (`/room/events`).

You can also run a standalone single-project room from the CLI (close the local editor first to release the data directory):

```sh
./build/gosx/storyboard-desk-go -data-dir /absolute/path/to/projects -share-project PROJECT_ID -port 4493
```

For remote collaborators over SSH, forward the loopback port (`ssh -N -L 127.0.0.1:4493:127.0.0.1:4493 user@host`). Behind a private HTTPS reverse proxy, add `-share-origin https://board.example.com`, preserve the public `Host` header, and forward WebSocket upgrades at `/room/events`.

### Hosted multi-collaborator site & GoSX Google OAuth

To serve all projects in one authenticated multi-collaborator site with role-based access (`owner`, `editor`, `viewer`), encrypted GoSX sessions, live collaborator presence (`/hosted/events`), rate limiting, and MCP access, start with `-hosted`:

```sh
./build/gosx/storyboard-desk-go \
  -hosted \
  -data-dir /absolute/path/to/projects \
  -host-addr 127.0.0.1:4492 \
  -public-origin https://studio.example.com
```

- `-host-addr` sets the listen address (default `127.0.0.1:4492`). Non-loopback listen addresses require `-public-origin` with an `https://` origin.
- `-session-secret` (or `STORYBOARD_SESSION_SECRET`, minimum 16 bytes) sets a persistent session signing/encryption key; if omitted, an ephemeral secret is generated per run.
- **Invite-code sign-in (`/join`)**: Owner, editor, and viewer invite codes can be configured via `STORYBOARD_HOST_TOKEN`, `STORYBOARD_EDITOR_INVITE`, and `STORYBOARD_VIEWER_INVITE` (or auto-generated and printed on startup).
- **GoSX Google OAuth (`/auth/google`, `/auth/google/callback`)**: When `STORYBOARD_GOOGLE_CLIENT_ID` and `STORYBOARD_GOOGLE_CLIENT_SECRET` (or `GOOGLE_CLIENT_ID` / `GOOGLE_CLIENT_SECRET`) are set, `/join` displays **Sign in with Google** using GoSX's built-in Google OIDC + PKCE flow. Access is fail-closed unless an email matches one of the configured allowlists/policies:

| Environment variable | Purpose |
| --- | --- |
| `STORYBOARD_GOOGLE_CLIENT_ID` / `STORYBOARD_GOOGLE_CLIENT_SECRET` | Google OAuth client credentials (enables Sign in with Google on `/join`) |
| `STORYBOARD_GOOGLE_REDIRECT_URL` | Optional explicit OAuth callback URL (defaults to `<public-origin>/auth/google/callback`) |
| `STORYBOARD_GOOGLE_OWNERS` | Comma-separated verified Google emails granted `owner` role |
| `STORYBOARD_GOOGLE_EDITORS` | Comma-separated verified Google emails granted `editor` role |
| `STORYBOARD_GOOGLE_VIEWERS` | Comma-separated verified Google emails granted `viewer` role |
| `STORYBOARD_GOOGLE_DOMAINS` | Comma-separated allowed email domains (assigned `STORYBOARD_GOOGLE_DEFAULT_ROLE` or `editor`) |
| `STORYBOARD_GOOGLE_DEFAULT_ROLE` | Fallback role (`editor` or `viewer`) for allowed domains or open studio sign-in |
| `STORYBOARD_MCP_TOKEN` | Bearer token for remote `POST /mcp` and `GET /api/webmcp/tools` clients (auto-generated if unset) |

## WebMCP & MCP integration

Storyboard Desk exposes a structured tool interface for both WebMCP-capable browsers and external MCP clients:

- **Browser WebMCP bridge (`navigator.modelContext`)**: The Go-WASM workspace client detects `navigator.modelContext` (`registerTool` or `provideContext`), fetches `GET /api/webmcp/tools`, and registers Storyboard Desk's structured tools automatically (becoming a clean no-op in browsers without WebMCP). Forms also publish declarative `toolname` and `tooldescription` attributes.
- **JSON-RPC 2.0 MCP endpoint (`POST /mcp`)**: Implements MCP (`2025-03-26`) `initialize`, `tools/list`, `tools/call`, and `resources/list` / `resources/read`. Local mode enforces loopback `Origin` and `X-Storyboard-CSRF`; hosted mode accepts either an authenticated browser session + CSRF token or `Authorization: Bearer <STORYBOARD_MCP_TOKEN>`.
- **Available tools**: Read-only queries (`storyboard_list_projects`, `storyboard_get_project`, `storyboard_list_shots`, `storyboard_get_shot`, `storyboard_get_blocking`, `storyboard_get_handoff`) and optimistic-revision editing tools (`storyboard_create_project` [owner], `storyboard_update_shot`, `storyboard_insert_shot`, `storyboard_move_shot`, `storyboard_update_blocking`, `storyboard_frame_actors`).
- **Strict money-safety guarantee**: Paid cloud generation, OpenRouter submission, billing, and allowance endpoints are **intentionally excluded** from both `GET /api/webmcp/tools` and `POST /mcp`. Automated browsers and MCP agents can plan, inspect, and stage shots, but can never initiate paid cloud generation or spend API credits.

## Generate with fal or OpenRouter

For a dialogue shot, lock the performance in **Scene audio**, approve the starter image, and open **Generate**. Choose the fal Seedance route, listen to the prepared audio excerpt, check the duration and estimate, then confirm against the project allowance. On a Mac, [Set Up fal Key.command](<Set Up fal Key.command>) saves the key in the login Keychain. **Production spending** lists recorded charges, billed units and outstanding reservations. Use a provider request ID to record a paid reject or work completed outside SBD.

### Google image and Veo generation

The **Generate** workspace calls supported Google image models and silent Veo video through **OpenRouter**. Your own OpenRouter API credits and account access are required; a Google/ChatGPT/Claude consumer subscription does not configure this route.

Stop an existing server before starting a credentialed session:

```sh
./build/gosx/storyboard-desk-go -ask-openrouter-key
```

The prompt hides your input and keeps it in server memory. It does not save the key to settings/projects or pass it to media/browser children. Existing `OPENROUTER_API_KEY` environment setups also work. On Mac, `STORYBOARD_OPENROUTER_KEYCHAIN_SERVICE` can select an existing Keychain item.

In the app, check the connection, review/approve a production brief, and set a project allowance. Inspect the exact prompt, reference images and reservation before confirming each request. Review and approve a finished starter image before creating video. New media returns unselected. Startup, exports and copying prompts do not create paid requests. There is no automatic retry.

The allowance includes confirmed charges and reservations. A failed request with unknown cost keeps its reservation. The image reservation is a conservative estimate, not a provider-enforced maximum charge. Price and availability are checked against the provider catalog on connection.

You can also copy prompts and manually use Flow, Grok, Claude or another tool, then import the resulting files. A handoff does not log into those services or send automatically.

## Storage and configuration

Projects live outside the checkout: `%LOCALAPPDATA%\Storyboard Desk` on Windows, `~/Library/Application Support/Storyboard Desk` on Mac, and `~/.local/share/storyboard-desk` (or XDG data home) on Linux. Each project retains its JSON, media, hashes, prompts and exports. Imports copy files; original source files stay in place. Keep your own backup of that data folder.

To use another folder, copy `settings.example.json` to **settings.local.json** and edit it. That local file is ignored by Git. Environment variables override local settings:

| Setting | Environment variable |
| --- | --- |
| Project folder | `STORYBOARD_DATA_DIR` |
| Local port (default 4492) | `STORYBOARD_PORT` |
| Optional Draw Things CLI | `STORYBOARD_DRAW_CLI` |
| Optional model folder / filename | `STORYBOARD_MODELS_DIR` / `STORYBOARD_DRAW_MODEL` |
| Optional Mini Meter executable | `STORYBOARD_METER` |
| Optional cached reference previews | `STORYBOARD_REFERENCE_CACHE` |
| FFmpeg / ffprobe executables | `STORYBOARD_FFMPEG` / `STORYBOARD_FFPROBE` |
| Media backend (`auto`, `ffmpeg`, `native`) | `STORYBOARD_MEDIA_BACKEND` |

An unavailable configured `/Volumes/...` drive is never replaced with a newly created empty drive folder. In local mode, the server binds to loopback and requires same-origin checks plus a per-run token for mutations; for multi-user remote access, use `-hosted` behind HTTPS with `-public-origin` and GoSX sessions/Google OAuth.

**Draw locally** is an optional advanced layout-sketch route. It is a Mac integration that requires Draw Things CLI, the configured local model and Mini Meter memory checks. It is not required for cloud generation or the imported-footage workflow. A local rough sketch is not a qualified character-identity render.

## Development

The workspace uses Go services, GoSX Node components, CSS and a Go-WASM editor engine. GoSX supplies the browser loader; application behavior lives in `gosx-host/client/*.go`. The packager builds and embeds the runtime automatically. Swift helpers are optional media adapters. Captured synthetic legacy projects and expected outputs keep compatibility checks independent of the retired runtime.

```sh
go -C gosx-host run ./cmd/client
go -C gosx-host test -race ./...
go -C gosx-host vet ./...
go -C gosx-host run ./cmd/package -target linux-amd64
# Optional browser checks: installed headless Chrome, driven entirely from Go.
go -C gosx-host test -tags browser -run '^TestWorkspaceGoClient' .

# Optional macOS AVFoundation helpers (Apple Command Line Tools required):
go -C gosx-host run ./cmd/native

# Use a separate data folder and port for development:
go -C gosx-host run . -browser -data-dir /path/to/development-projects -init-data-dir -port 4493
```

Tests use temporary stores and fake cloud clients; they do not spend model credits. GitHub CI runs Go tests on Windows, Linux and Mac, exercises actual FFmpeg exports, and builds the GoSX packages and optional Mac helpers. See the [retirement verification](docs/gosx-retirement-verification.json) for executed checks and remaining target-specific limits.

The [physical Apple Silicon Mac verification](docs/gosx-mac-verification.json) records native builds, media helpers, exports and a real file-picker import through Peekaboo. The updated native Go-WASM window and macOS Save cancellation, reopening and saving pass; the saved ZIP has valid CRCs and preserves the project and source media. Custom filenames and folders containing spaces and Unicode also pass. Foreground checks ran only during idle periods. The [Go editor verification](docs/gosx-go-client-verification.json) records browser behavior and generated runtime checks.

This repository contains application source and a generic demo. Personal projects, lyrics, reference/media libraries, cloud-job receipts, handoff packets, logs, local configuration and built executables are excluded by an explicit source allowlist. No license for public redistribution has been selected.
