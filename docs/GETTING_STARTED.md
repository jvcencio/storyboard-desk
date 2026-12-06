# First session in Storyboard Desk

## Plan a song on Mac

1. Double-click **Start Christmas Song Pilot.command** in the repository to reopen your song. For a new song, enter its title, starting idea and any lyrics under **Start a song**. Use **A new story → Start song planning** for additional songs. In **Creator notes**, save an idea and choose **Use as direction** to include it as the accepted concept in future requests.
2. Create an API key in the Anthropic workspace you want billed. Copy it for the next step. [Anthropic Console keys](https://platform.claude.com/settings/keys)
3. Double-click **Set Up Claude Key.command**. Paste the key at the hidden password prompt, press Return and repeat if prompted. The script saves a generic password named **Storyboard Desk Claude** with account **StoryboardDesk** in your default Mac keychain. Run the same script to replace the key.
4. In **Song planning → Claude & allowance**, choose **Check Claude connection**. This reads the key and looks up the model. Song text is sent only when you authorize a task. A 401 usually means you need a fresh key. For a 403 or 404, check the key's workspace and model access.
5. Choose **Save allowance** to authorize a total planning allowance for this song. The initial balance is zero and the form suggests $5. In **Ask Claude**, choose **Explore concepts**, enter a request, check **Authorize this paid planning request**, and select **Send to Claude**. Other projects stay available while it runs.
6. Review the options, select a direction and choose **Apply selected items**. Then request a treatment or shot outline. Select only the edits you want. The app prompts you to review an older proposal against the current song. **Research references** allows one web search and requires sources cited by the provider. Web search must be enabled in your Anthropic workspace. [Web search setup](https://platform.claude.com/docs/en/agents-and-tools/tool-use/web-search-tool)

A Claude key scoped to a single workspace needs only the Keychain step. For a key with access to multiple workspaces, copy the **ID** of the workspace to use. Add the `anthropic_workspace_id` field to the app's `settings.local.json` (for example, `"anthropic_workspace_id": "wrkspc_YourWorkspaceID"`). Reopen the pilot and choose **Check Claude connection**. You can also supply this ID through `STORYBOARD_ANTHROPIC_WORKSPACE_ID`. The API key itself belongs in Keychain. [Claude Console workspaces](https://platform.claude.com/settings/workspaces) · [Claude workspace selection](https://platform.claude.com/docs/en/manage-claude/authentication)

To connect OpenAI, create a key for the API project you want billed and double-click **Set Up OpenAI Key.command**. Paste at the hidden prompt. In **Song planning**, select **OpenAI** above the task and choose **Check OpenAI connection**. You can switch providers between research, treatment and shot-design requests. The keychain items are separate. [OpenAI project keys](https://platform.openai.com/api-keys)

Each song starts with a shared planning allowance of $0. Sending a task reserves an amount against that allowance. A completed receipt replaces the reservation with an estimate from reported token usage and search calls. Each provider supplies the final bill. Missing usage keeps the reservation. Check provider activity after an interrupted submission. OpenRouter media generation has its own allowance.

| Provider and model | Writing reservation | Research reservation |
| --- | ---: | ---: |
| Anthropic Messages · `claude-sonnet-4-6` | $0.32 | $3.40 |
| OpenAI Responses · `gpt-5.4-mini-2026-03-17` | $0.09 | $0.45 |

Both integrations cap output at 3,000 tokens. Claude estimates use $3 per million input tokens and $15 per million output tokens. OpenAI estimates use $0.75 per million input tokens, $0.075 for cached input and $4.50 for output. Both include $0.01 per web search. OpenAI requests use standard processing and disable response storage. [Anthropic pricing](https://platform.claude.com/docs/en/about-claude/pricing) · [OpenAI model rates](https://developers.openai.com/api/docs/models/gpt-5.4-mini) · [OpenAI tool pricing](https://developers.openai.com/api/docs/pricing)

The pilot stores projects in `~/Library/Application Support/Storyboard Desk Christmas Pilot`. Quit with Control-C in the pilot launcher. To carry everything to another folder or Mac, close the app and copy the entire pilot data folder to a new location. The app holds a single-writer lock. Each project's `project.json` contains its conversation, accepted choices, retrieved citations, task receipts and revision. A review ZIP includes that record and selected media. Template import creates new identities. Restore the full folder to resume a film with its original media and IDs. Configure the key separately on each machine.

For a foreground server on another platform, set `ANTHROPIC_API_KEY` or `OPENAI_API_KEY` in the server environment. The server removes these keys from the environment before launching the editor or media tools.

## Learn the board without an API key

Build with `go -C gosx-host run ./cmd/package`, then use **Start Storyboard Desk**. Windows opens GoSX natively; Mac/Linux use the GoSX browser workspace. Existing projects appear from the configured data folder. For a new workspace, create a project or import the reusable template. Pick a shot and edit **Purpose**, **Composition**, **Action** and **Camera**. Save it, then insert a shot before or after it. Shot identity stays stable when reordering.

Import an image as a composition candidate or finished image. These are different stages: a rough composition helps with framing; a finished image is the reviewed starter for animation. Select the take you want. Approving an image does not generate a video.

Import a short H.264 MP4 and review it under **Clips**. Save its in/out range or keep several options. **Review sequence** previews the board; **Export package** is a source/prompt handoff, not a finished combined movie.

## Try the music-video workflow

Create a project with **Music video** enabled. Use **Music & lyrics** to attach a PCM WAV and paste your lyrics. Text is retained as supplied; shot allocations and musical alignment are separate choices.

Import your clips, then open **Song sections**. You can name a section such as Chorus 1, or use **Split time range** for rough fifteen-second working portions and label them later. A time boundary is a guide you provide, not something the app inferred from the recording.

Use **Collect footage** to add source clips from **Media Library**. The coverage bin holds alternatives independently from the optional rough assembly. Edit an option to set its preferred range, angle, musical tag and notes. Reservation is optional; it can keep a clip exclusive to one section, but is never applied automatically.

Choose **Preferred source ranges** and export a selects reel. You get one silent MP4 plus source-cut maps. For example, collect 24 seconds for a 15-second chorus, then split and trim it in iMovie. The app does not fit the footage to fifteen seconds for you. Keep the original song as your soundtrack.

The separate **Export editor package** action can include individual silent source ranges, handles, song/cue metadata and Final Cut XML. Actual import behavior depends on your editor; the simple MP4 reel is the most direct route for the external editing workflow.

## Block a shot before you generate

Image and video models follow a picture of the staging better than a paragraph about it. Blocking gives them that picture.

1. Open a shot and choose **Edit blocking**. You get a stage measured in metres, with a **Plan** view from above and a **Camera** view.
2. In **Plan**, pick an actor and click or drag to place them. Set which way they face, their height and their colour. **Add actor** and **Remove** change who is in the shot. Name each actor after the character.
3. Give each actor a **Pose** (standing, walking, sitting, kneeling, crouching, lying down), an **Arms** position and a direction to look. The figures are jointed clay mannequins; a seated one gets a plain block to sit on.
4. Set the camera's position, pan, tilt and lens, then check the frame in **Camera**. In **Plan**, a wedge shows what the camera sees. Choose a **Key light**: it is named relative to the camera, and each figure's shadow shows where it falls.
5. **Save blocking**, switch to **Camera**, and choose **Capture camera poster**. The poster is tied to the scene you saved; change the scene and you capture a new one.
6. Choose **Use poster as composition sketch**. The poster becomes a sketch take, and the shot's image prompt gains a short legend, for example "the orange figure is Mara (seated, arms crossed)". A key light you changed is named there too. In **Generate**, tick the blocking study next to your character references.

The figures are placeholders. The legend tells the model to replace each one with the named character and to keep its position, pose, scale and facing. If the shot already has an approved starter image, the new sketch is added without being selected, so your approval stays in force until you choose to select it.

## Generate an image, then a video

1. Start a session with your own key using `./build/gosx/storyboard-desk-go -ask-openrouter-key` (Windows: use the `.exe`). No key is saved by this command.
2. In **Generate**, check the OpenRouter connection and review the production brief. Set a modest project allowance.
3. Choose a shot and an image model. Attach actual project reference images; a text description or web URL alone does not condition identity.
4. Edit the image prompt. Review its exact references and reservation, then confirm that one request.
5. Inspect the returned image in the shot editor. Select and approve it only if its identity, pose, props and framing are useful.
6. Prepare a video from that starter. Edit the motion prompt around one simple visible action. Video requests use audio off.
7. Review the quote, confirm, and wait. A new clip arrives as an unselected option. Inspect it before collecting a preferred range into a section.

Look at the whole take. A good starter does not guarantee stable hands, props, faces or endings. Trim before drift or reference-sheet tails. Different angles and takes can help the edit without requiring a perfect match.

## Compare versions and close an edit

1. Import the two cuts in **Media Library**. Attach the PCM soundtrack for a song or lock the performance for a dialogue scene. In **Compare cuts**, choose the two files, their starting frames, the shared audio start and the length. All four frame fields use the displayed comparison frame rate. Include the lead-in and exit when a handoff is the question.
2. Name the point to review and the performance to protect. A cue such as `3751 | Crib rail` marks that frame in the shared audio. Play the side-by-side comparison, step a frame or jump to a cue.
3. To get an independent review, confirm the displayed reservation for each reviewer you want. Claude receives frame grids and measured quiet intervals. Neon receives the sound-on preview, the isolated audio and the grids. Both use the project allowance shown in **Generate**. An interrupted submission retains its reservation for reconciliation.
4. Record a finding at a master frame and give it a status. Save the director’s decision for the passage. When creating the next comparison, choose whether to carry its open findings and protected choices. **Saved comparisons** reopens an earlier version. The review package includes the previews, project decisions and recorded jobs.

## Scout footage and package a release

Use **Scouting library → Save a found moment** for a clip or image. Enter where you found it and why it matters. For a clip, the last frame is exclusive and the frame numbers use the source frame rate. Constant-frame-rate video supports exact source ranges. Open a project to copy the moment to a shot. The shelf shows each shot placement and its range.

In **Exports → Release masters**, attach the exported picture file and any separate audio, timed captions, credit artwork or thumbnail. Choose the exact files, name the release version, and optionally link an approved passage. **Verify files and export package** creates a ZIP containing the selected files and their SHA-256 hashes in `release.json`. The ZIP appears in the Exports list. On another machine, run `storyboard-desk-go -verify-release /path/to/release.zip` to check every file against its recorded hash. Use **Link this version to its upload** when you have its destination URL. Media imports accept individual files up to 256 MiB.

## Common questions

**Where are my projects?** Windows: `%LOCALAPPDATA%\Storyboard Desk`; Mac: `~/Library/Application Support/Storyboard Desk`; Linux: `~/.local/share/storyboard-desk` (or your XDG data home). The app shows the active data path. The Git checkout is separate from project storage.

**Why is video export unavailable?** Install FFmpeg and ffprobe on PATH. On Mac, you can alternatively run `go -C gosx-host run ./cmd/native` after installing Apple Command Line Tools. See [platform setup](PORTABILITY.md).

**Why do file contents not match the extension?** The copied bytes do not identify the format named by the file's extension. Export the original file as PNG, JPEG, WebP or a supported video format and import that export. Renaming an extension does not convert the contents. Failed imports leave the project and source file unchanged.

**Why does Draw locally need extra setup?** It is a separate optional Draw Things / model / Mini Meter route. Imported media and cloud generation do not depend on it.

**Why did an image need approval again?** Approval is tied to the selected image and visual context. Changing shared references can invalidate existing approvals. Reinspect the same image before renewing approval; this step itself does not spend credits.

**Did a failed request cost money?** A missing reported cost means unsettled, not free. Its reservation stays held. Inspect provider activity and the existing job before considering another paid request.

**Can I use this as an editor?** SBD plans, organizes, generates and prepares footage. The currently qualified music-video workflow finishes the edit in iMovie or another editor. Automatic audio synchronization, a complete editing timeline and publishing are future work.
