# First session in Storyboard Desk

## Song auditions in Storyboard Lab

**Check a recording before downloading.** Open **Check song compatibility before downloading**. On the sample board choose **Try a sample comparison**. For Suno, copy the request into a connected chat, identify the recordings there, then paste or open the resulting timing CSV. Lab makes no Suno calls. You can also open a saved A/B comparison, or compare the loaded pair under **Save or resume an A/B comparison** after matching at least three cues.

The first column after `cue` is the master. Use one to eight alternatives. Include `duration_s` on row two and 3–100 shared cues in increasing seconds. Mark one cue with `*` to align it. **As supplied** uses that alignment, starts at zero without a mark, or keeps saved starts from a comparison. **Best single start** finds one trim per alternative with the most matches without adding gaps. Ties favor lower total timing error, then an earlier start. Neither view changes the edit.

Expand a take to see where each word lands. Check highlighted shot changes even for close matches. **Save offline report** includes the board title, shot titles, timing labels, recording names and any supplied Suno song links. Keep private reports local. Timing estimates alone cannot verify how different a take sounds.

**Fast start.** On the fresh **Crossing at Dawn** board, choose **Compare two songs** under **Try the sample**. Both local examples load with the chorus selected. Choose **Apply to B** and follow the link to **Play A then B**. Press the button to listen. The other sample shortcuts open a Suno timing brief, two alternate stills and the missing clips list.

**Try it without a song.** From the fresh **Crossing at Dawn** board, open **Song auditions → Try two example tracks**. Select B, click the **7.500 s · Chorus** cue, then use **Match a song moment to a cut** to choose shot **030** and click **Match cut**. Picture now starts 1.500 seconds into B. Switch to A and the chorus starts on the same shot at 6.000 seconds. Press play to listen. The lab creates both instrumental examples on your Mac. No account or downloads are needed. Clear both slots to try your own files.

Choose **Play A then B** to hear the same shot twice, once per take. **Loop this shot** repeats the selected recording. Each track must cover the full shot after its own offset. The picture shows which take is playing. Stop or press Escape to return to your edit position. Comparing leaves your cue text, shot plan preview and downloads in place.

With FFmpeg available, the sample also has two animated shots. Choose **Play selected clips** and play from the beginning. The first shot holds its still for the last second. The second has a spare second you can try trimming. The final shots deliberately leave gaps for Readiness to find.

1. Open **Start Storyboard Lab.command** for a sample board. For a private copy of a saved project, use option **7** in **Storyboard Desk Tools.command**. Open **Song auditions**.
2. Choose a local MP3 or WAV for A and optionally B. Try a Suno download you already have or another recording. The board shows stills and posters for each shot’s planned length, including shots awaiting a picture. You can jump to any shot. The saved soundtrack, scene recordings, song sections and actual clips stay unchanged. You can also expand **Use a saved recording** to load a current or earlier master into A or B. This brings in that recording’s cue and section starts. Labels starting together share one line. Choose **Clear** to free the slot.
3. Play or seek to the first moment you want picture and choose **Start picture here**. The offset is specific to that take. Switch takes to pause at the same point on the board. A short recording can only play to its end.
4. If the board has selected clips with measured timing, enable **Play selected clips**. The preview uses one muted video at a time, starting at the saved trim. The song continues through missing or short clips. Watch the indicator for gaps, loading and still frames. Playback is for auditioning the cut and can drift while a clip loads.
5. Paste cue times measured from the start of the file. Use one line per cue in increasing order, for example `3.250 | Chorus`, `00:03.250` followed by a tab and a label, or `[00:03.250]Chorus`. Choose a cue to see its shot. A cue on a cut belongs to the incoming shot.
6. You can also choose **Mark cue** while listening. Rename the inserted marker in the text box. To line up the chorus, click its cue, expand **Match a song moment to a cut**, select a shot and click **Match cut**. This moves the picture start for this take. If the cue is too early, choose an earlier shot or a later cue.
7. Choose **Download CSV** for each take you want to remember. It includes the filename, track duration, offset, cue labels, song times and matching shot positions. Keep that file private. Changing the audio clears that take’s cues. Leaving the page clears the audition.
8. To resume, select the same audio and choose **Open a cue sheet or timing file**. Open the CSV and check the preview before choosing **Use these timings**. The lab checks the filename and duration, restores the offset and maps cues to the current board. LRC, plain subtitles, text and tab-separated timings use the take’s current offset. Imports stay in this tab.

Open an LRC, SRT or WebVTT file timed from the start of the recording. LRC files can include common header tags and several timestamps on a repeated line. Apply any nonzero LRC offset to the times first. Use plain captions with blank lines between blocks. For SRT and WebVTT, the lab keeps the caption start and joins the lines of text. It leaves out the end time. Check the preview against the intended take. **Undo timing import** restores the previous text and picture start until you edit the timing, choose another file or switch takes.

**Draft captions from these cues** turns the active take’s cue labels into SRT and WebVTT. Choose **Song start** for the complete recording. Choose **Picture start** to subtract the take’s picture offset and omit cues starting outside the board. Set the maximum hold and choose **Preview captions**. Each caption ends at the next cue, the hold limit or the end of the chosen interval, whichever comes first. These are estimated ends, including for imported captions. Review short lines and remove any section names you don’t want in the captions. Download the result before changing takes. You can add it as a Captions file in Exports.

For files up to 64 MiB the browser can add a SHA-256 fingerprint of the audio to the CSV. **Audio matches** means the file bytes match the saved fingerprint. A different mix with the same name and length will fail this check. Use the original file, including its tags. If the browser cannot fingerprint the audio, the download will say it checks only the name and length. Check these sheets and older CSVs by ear.

**Optional Suno timing request.** Expand **Get timings from Suno** to copy a generic request. In a separate assistant with the [official Suno connector](https://help.suno.com/en/articles/14551361), identify the exact song version. Paste the returned timings into the lab and check them by ear. Availability and formatting can vary. The lab never signs in, sends project material to Suno or generates music. [Suno account and credit details](https://help.suno.com/en/articles/14486145) and [download availability](https://help.suno.com/en/articles/13876865) apply separately. **Music & lyrics** still expects a PCM WAV for a saved master.

### Compare two versions of a song

On a lab copy with a saved master, open **Readiness → Audition current master**. The current recording opens paused in A with its cue and section starts. Selected clips are enabled when available. Choose an alternate WAV or MP3 in B, jump to a shot and try **Play A then B**. A warning appears if the two files have identical fingerprints, even under different names. You can still compare different offsets of the same recording. The regular **Song auditions** tab opens with empty slots.

Open **Compare cue timing across A and B**. Unique labels match automatically, ignoring letter case and extra spaces. For repeated choruses or differently named sections, use **Pair unmatched cues**. Choose a time and label in each take, then **Pair cues**. A cue belongs to just one pair. The table shows where each cue currently lands on the board and how much earlier or later B arrives.

Pairing leaves the cue lists and offsets alone. **Undo last pair** removes the latest manual match. **Undo alignment** reverses the last applied start separately. Direct text edits, timing imports and track changes clear manual pairs. Waveform moves keep the pairs intact. Include the comparison CSV if you need a record of your choices.

Choose **Chorus** and preview adjusting B. On the sample, all four pairs line up if picture starts 1.500 seconds into B. Check the other rows for timing differences that would remain. **Apply to B** changes its picture start and pauses on that cue. Listen with **Play A then B**. **Undo alignment** restores the previous start until you change the cues, recordings or start times.

**Download current comparison** saves the active offsets and matching labels, filenames, times, shot titles and positions. Check this CSV before sharing.

To keep working later, expand **Save or resume an A/B comparison** and choose **Save comparison file**. This local JSON includes both filenames, fingerprints, cue text, picture starts and manual pairs. Keep the original recordings separately. Open the file in Song auditions and load the indicated recordings in slots A and B. The browser checks their SHA-256 fingerprints and durations before enabling **Restore both takes’ timings**. The same audio can have a new name. **Undo restore** works until the next timing, pairing or recording change. For an individual track, use its cue sheet CSV.

### Place cues on the waveform

Open **Waveform** in Song auditions. Orange ticks above the waveform show picture cuts. Blue dots below it show song cues. Drag the playhead, or use the arrow keys while it has focus to move one millisecond. Switch to a two- or ten-second view for a closer look. The nudge buttons move 10 or 100 milliseconds at a time.

Choose a cue from the list, listen for its entrance and select **Move cue to playhead**. A cue must stay between its neighbors. **Undo move** restores its previous timing before you choose another cue, edit the timings or switch takes. **Mark cue** inserts a new marker. These controls affect only the audition. A saved cue will stay at its original time even if you later add a different cue.

When the whole sheet starts late or early, choose one cue and pause on its correct entrance. Set **Move** to **All cues in this take**. If only the lines after an edit are off, select the first affected line and choose **This cue and later cues**. Review the count, shift and new time range, then choose **Shift cues**. The shifted lines keep their spacing and manual A/B pairings. **Undo move** restores the previous timings. The lab blocks any shift that would cross a previous line or run outside the song.

The browser decodes the waveform on demand for supported mono or stereo tracks up to 64 MiB and ten minutes. Decoders and playback precision vary. The regular player works independently.

### Add selected cues to a lab board

Attach the PCM WAV to a temporary lab board in **Music & lyrics**. In **Song auditions → Use a saved recording**, choose the current WAV. Mark cues, paste timings or open a matching CSV. Then choose **Preview new cues in lab**. This sends the timings and labels to the local lab and opens a review tab. This action is available only for the current saved WAV.

The review skips times already occupied by a cue or section in the current song. New labels can contain up to 100 characters. Uncheck any doubtful lines. **Add cues** verifies the WAV and saves the selection in one revision. The Episode map shows the result. Cue times are always relative to the start of the recording. The audition offset stays in the original tab. If the project changed, download the CSV from the audition and reopen it against the updated board before reviewing again.

### Review saved cues

In **Music & lyrics**, search by label or time. Choose a cue to hear it or click it again to pause. A saved end time stops playback. Earlier recordings and read-only inspection support listening and searching.

On the current lab recording, choose **Edit** next to a cue. Scrub the audio player and use **Set start** and **Set end**, or type seconds. Clear the end for a single marker. **Listen to draft** plays the proposed timing. **Save cue** updates that cue on the current recording after checking its contents. **Remove cue** asks for confirmation.

### If you only have an MP3

Choose a local MP3 in **Song auditions**. Open **Make a working WAV from this MP3** below the cue list and choose **Prepare WAV**. The browser decodes a mono or stereo recording up to six minutes and 64 MiB into a 16-bit, 44.1 kHz WAV. This conversion keeps the full timeline. It cannot recover sound lost to MP3 compression. Prefer the original WAV when you have one.

Use **Download WAV** before switching takes, or [start a new lab board](#make-a-separate-storyboard-from-a-song) with the WAV. If you have markers, also choose **Download CSV for this WAV**. The regular cue sheet above belongs to the MP3. Keep the WAV filename unchanged, attach it in **Music & lyrics** on a trial or new lab board, then open the matching CSV against the saved WAV. Check playback near the first and last cues since decoding can shift timing slightly. Nothing is added to a board during conversion.

### Try a tempo before generating music

In **Song auditions**, open **Find a tempo and draft a Suno brief**. On the example board, 80 BPM places all five cuts at the start of a bar. Pick **030** for a musical change around six seconds and enter a sound such as “warm piano, brushed drums.” **Load click track** fills an empty take. Press play and watch where the higher clicks fall. You can put a second tempo or your own recording in the other slot.

The lab tests whole tempos from 60 to 160 BPM. It favors cuts within 50 milliseconds of a beat, then cuts near the first beat of a bar. The pulse starts at zero in 4/4. Only transitions between shots count. You can enter a whole tempo from 40 to 200 BPM. The lab makes click tracks in this tab for boards up to ten minutes long. The score describes the planned cuts. It cannot detect the tempo of a song you load.

Read the instrumental brief before choosing **Copy brief**. It contains only the tempo, target duration, optional change time and sound text you type. You decide whether to paste it into Suno. A generated track may miss these timings. Compare the result against the click track and mark the actual change by ear. Storyboard Desk has no Suno account access and spends no credits.

### Make a separate storyboard from a song

For instrumental tracks with a steady tempo, open **Plan a new storyboard from this take** and choose **Musical bars**. Pick 3/4 or 4/4, pause on the first downbeat and choose **Use playhead**. Enter the BPM or pause at the start of bar 5 and choose **Measure four bars**. Try the example B, with the downbeat at 1.500 seconds and bar 5 at 13.500 seconds. The result is 80 BPM in 4/4. You can mark every one, two or four bars. Check later cuts by ear for tempo changes.

Each take keeps these bar settings while it is loaded. A new board with a WAV receives the bar times you preview. Your lyric timings remain in the audition. Comparison files keep lyric cues and offsets, so record your bar settings separately.

Choose a take with timings and open **Plan a new storyboard from this take**. Pick a minimum shot length and format. Turn on **Include labels** only if you want text from the cues in the shot titles, sound notes and saved cues. **Preview shot list** groups nearby cues and splits spans longer than ten seconds. The new board follows the entire song from zero. The audition offset belongs to the board you were comparing.

Choose **Play plan** to hear the song while the proposed list highlights each shot. Select a shot number to start at its cut. Press Escape to stop. This plays the chosen take from its own song time and leaves the main playhead in place.

Under **Take shot timings to an editor**, the CSV gives each planned shot’s start, end, duration and format. It includes the titles and notes shown in the preview. The SRT shows only shot numbers, each held until the next cut. Place it at the start of the full song to check the rhythm in an editor. These downloads use the new shot list after grouping and splitting.

**Create new lab board** opens an independent project in a new tab. Your audition stays open. **Download template** saves a reusable JSON file for **A new story → Start from a template**. Both options leave out the audio, saved cue list, other media and approvals.

For a board with sound, open **Include a WAV and cue times**. Check the filename and cue count, then choose **Copy WAV and create new lab board**. This sends the chosen file and timings to the local lab. Use a PCM WAV up to 64 MiB, either example, or a working WAV prepared from your MP3. The lab verifies the recording and its duration, then opens **Music & lyrics** on the new board. Every cue keeps its song time, even when several cues share a shot. Cues get numbers unless you opt in to labels. Saved project tracks stay with their original boards.

To keep the new board with its audio, use **Keep this project → Download project ZIP** in the new tab before closing the temporary lab.

## Readiness and takes

**Starters to review** includes shots missing both a starter and a clip, plus unresolved starter selections. A clip can stand on its own. **Short clips** flags a measured gap of 1 ms or more. Smaller differences between frame lengths and shot times count toward coverage. Readiness shows their total and marks the individual takes. This leaves the exact media, trim points and song coverage totals unchanged.

**Song coverage** compares the entire board’s planned duration with the master, even with a scene filter. Matching lengths do not guarantee that every shot has footage. If you edit shot by shot, section planning is optional. Once you add sections, check this panel for gaps, overlaps or timings from other recordings.

In the lab or inspector, **Readiness → Shot list → Find footage for gaps** looks at the shots in the current filter. It checks for a longer trim of a short selection or up to three original takes on the same shot with enough measured time. It prioritizes clips marked Candidate and skips binned, avoided and placed takes. Open a suggestion to review the range or compare it against the current selection. The quick file check covers availability and saved size. Use **Verify contents** for checksum verification. You can try **Fit to shot** in the lab.

In the lab, choose **Move shot…** in the brief to move a shot any distance. Pick **Before** or **After** and the destination shot. **Preview move** shows the new order, timing, changes to reviews and audio locks, and song markers that would fall on a different shot. **Apply move** checks the revision again and returns to the moved shot in the full sequence. When filtering by scene, **Move…** replaces the arrows so you can see the surrounding shots before committing.

**Adjust next cut…** in the lab’s shot brief or Episode map moves the boundary with the next shot in the full sequence, even across a scene filter. Set a time in seconds from the start of the sequence or choose an available cue or section on the current song. Each shot stays between 1 and 60 seconds. The pair keeps its total duration and later shots keep their start times. Look for clip shortages, displaced markers and changes to approvals or scene locks.

Use **Play saved cut** and **Play proposed cut** to hear the same excerpt and watch the highlighted shot change. Without a song covering both cuts, the preview runs silently. The slider checks the timing without playing audio. Choose **Apply cut** to save both durations together. **Undo cut** restores them until the next save on that board or the end of the lab session. The source trims, soundtrack and cue times stay in place.

Use **Episode map** for a complete view of the sequence. Scene links follow the order on the board, including returns to the same scene. For projects with a saved song, choose a cue or **From shot start** to listen from there. **Find shot** takes you to the current position. Cues on the exact cut appear with the incoming shot. Cues beyond the planned sequence appear under **After picture**. Only the current master’s cues and section starts appear on the map.

On **Storyboard**, choose a scene or the whole episode and click **Filter**. **Find a shot** narrows the visible cards by title, scene or purpose. Enter `#030` for an exact shot number. Press Enter to focus the first matching brief link, then Enter to open it. Escape clears the search. Try **Compact list** on a long board. Clear the search before reordering. Searching leaves any draft in the editor.

Use **Previous** and **Next** in the brief to step through the chosen scene. Times and shot numbers follow the whole episode. **Show card** returns to the selected card, clearing a search if necessary. **Takes** and **Review from here** open that shot directly.

**Review from here** starts at the chosen shot in the full sequence. Use **Jump to shot** or **Jump to range** to move to a different cut. The time beside each title is its start in the sequence or song. The slider pauses playback and moves within the playable part of that shot or range. It leaves saved trims alone. Preview stops at gaps. Closing a song preview pauses both picture and audio.

Choose a scene and **Filter**, then select a count such as **Short clips**. **Download … CSV** saves this shot list with original shot numbers, full-sequence start times, targets, selected filenames, source ranges, direction status and scene audio locks. The sheet uses the revision shown on screen. Refresh first if someone else saved a change. Generation and planning activity, song coverage, audio locks and source file checks cover the whole project.

In the lab or inspector, expand **Printable storyboard** above the shot list. Choose whether to include shot purpose and current song cue labels, then download the HTML file. Open it offline to review or print. The sheet includes project and shot titles, scene names, saved timings, starter approval and clip coverage. It shows small copies of selected starter images, sketches or clip posters after checking their saved hashes. A missing, changed or unsupported picture gets a placeholder. Uncheck browser print headers and footers to keep local paths off paper. Preview the result before sharing.

**Check source files** on Readiness is optional. Use **Quick check** to spot missing or resized files. **Verify contents** reads files with saved checksums, so allow extra time on a large project. Both check current and earlier soundtracks, release files, scene audio takes, visual references and every shot take, including binned ones. The report links shot issues back to their takes. Older files without checksums appear separately. The report describes the revision you opened and never repairs, replaces or moves media. Generated posters and unlisted files are outside this check.

In a lab or read-only inspection, expand **Identical contents** after **Verify contents** to review distinct paths that matched the same saved SHA-256 checksum. Follow a take link to check its uses or choose **Download all matching paths CSV** in the browser for the complete list. Multiple placements of one file count once. Identical files can represent intentional versions, with separate approvals and trims. The byte count measures logical file sizes and can exceed the space used on disk.

Before importing media, a reference image or a master WAV in the lab, choose a file and **Check for an existing copy**. The browser calculates its SHA-256 in 1 MiB chunks and sends the fingerprint to the local app. It checks up to three paths in the current project. A matching take link opens separately. A saved fingerprint alone cannot prove that the file is still intact. This check never imports anything. If the file extension conflicts with **Import as**, choose the correct type before copying.

In the lab or read-only inspector you can watch the file count and cancel a running check. If the board changes during the scan, refresh and run it again. When a finding affects a selected starter or clip, its shot shows a warning alongside the saved status. **Download findings CSV** keeps the source labels, relative file paths and findings for follow-up. **Dismiss report** clears the results and shot warnings.

Open **Readiness** for a project overview. Choose a count to filter shots. The shot title opens the brief. The starter and footage columns open the corresponding library. Durations come from saved trim points and source metadata. A clip with no measured end is listed separately until you open the clip and save a range. A starter is optional for imported footage. Approvals refer to image generation.

**Song coverage** shows the parts of the current recording that fall outside any section or inside multiple sections. Shared time counts once, even when three sections overlap. Check whether each overlap is intentional. Earlier recordings keep their own section lists.

In the lab, choose **Plan sections** beside an unassigned range. If it contains saved cues, select the ones that should start a section and choose **Preview sections**. Leave all cues clear for a single section. Listen to the proposed ranges, change the names and tags, then add the group. Only cues from the current WAV are offered. This works with timings you reviewed and added from a song audition. **Undo last section edit** in Song sections reverses the group in one step if it’s the latest edit.

For music projects, the coverage bars compare usable preferred ranges included in the handoff with section length. The rough assembly counts only footage that fits inside the cut. An unavailable range leaves a gap in its original spot. Choose a section name to review the ranges and preview the cut against the song. Export checks the actual files.

In audio-first projects the scene list identifies missing or outdated locks. Open findings include saved cuts.

Expand **Review open items** in Readiness for the project’s unfinished generation requests, unsettled planning tasks and open findings. Shot links lead to the full sequence. A scene filter only narrows the shot list. Read-only inspection shows saved status without resuming any work. In a one-project trial the generation receipts stay in the original workspace. Use **Inspect** there for their latest saved status.

In **Media Library**, choose a shot, a scope and a status. Search by filename, shot, scene, take number, review notes or angle. Press **Apply filters**. The destination named above the file picker is where an upload will go. The library shows up to 12 takes per page. **Pin for comparison** keeps a take while you browse other shots. Choose **Compare with pinned take** to see the pair without changing either selection. Two playable clips share a muted transport and scrubber aligned to the saved in points. Playback ends at the shorter range. **Clear comparison** removes the pair from the view.

Search for `#030` to find the shot numbered 030 on the current board. Add more text to narrow it down, such as `#030 take 2`. If your scope hides that shot, use **Search whole project** in the empty results. For three or more pages, type a page number and press **Go**. Your filters, upload destination and comparison stay in place.

In the lab, look above the import area after selecting or approving a take, saving a trim or clip review, binning a take or restoring it. **Undo** returns those fields to their previous values in a new saved revision. It preserves the bin history. This option lasts until the next save on that board or the end of the lab session. Placing footage has its own **Undo last footage placement** control.

When comparing two stills, choose **Split view** and drag across the image or use the slider. Use **A only** and **B only** to switch between frames. Zoom to 2× or 4× and scroll to pan. The images keep their original proportions. The titles above the images open their source cards.

Choose **Contact sheet** for up to 36 thumbnails per page without loading the video players. Open a thumbnail to jump to that take's detailed controls. Use **Type** to limit results to clips, keyframes or sketches.

In the lab or inspector, choose **Compare with selected** on an alternate thumbnail to see it alongside the current take, even if a filter hides that selection. Clear any existing pin first. For two takes of the same type on one shot, the lab shows the effect on approval or clip coverage. Use **Select B** to change the selection or **Select & approve B** to approve the new starter too. Check the shot number above the buttons. The import destination stays where you left it.

Storyboard, Scouting library and Contact sheet can resize large stills in memory for browsing. The first visit may take a moment. The app keeps up to 24 MiB of recent encoded previews in memory and creates no files in the workspace. Some images, including those beyond the resize limits, use the original directly. Detailed cards, comparison and sequence review always use the original image.

**Scouting library** shows 12 moments per page, newest first. Search by title, filename, source or note. Filter by images, clips and placement across readable boards in this workspace. Open a placement to see its exact take. Binned copies appear separately. An inspector can browse the shared library even before a project exists.

In the lab, choose a **Copy destination** and press **Copy to shot** on the moment you want. Each copy keeps its source information. The existing selection stays in place. A copy already in that shot's bin can be restored from its take card. Shared Scouting files belong to full workspace checkpoints. Single-project copies contain only the takes that you copied into that board.

Use **Verify this page** to check the contents of the visible sources against the saved Scouting records. A missing or changed file stays in the list for investigation. It cannot be copied to a shot. Full workspace verification and comparison also report Scouting issues, separately from errors in a project's own media.

Expand **Where this take is used** to follow saved links to other shots, clips that list a starter, or song section ranges. On placed clips, **Open original clip** returns to the source. Review any warnings in **Take bin** before binning a selected or referenced take.

For a clip, pause or scrub the source video, then choose **Set in** or **Set out**. You can also type exact seconds. **Play range** previews the result. **Full clip** resets both draft points. **Fit to shot** keeps the in point and sets the out point to match the target. If the end of the file comes too soon, both points move earlier by the shortage. It is unavailable when the source is too short or the range already fits. The duration check shows the target and any shortage before you save. **Use this source elsewhere** has its own range and destination. Placing footage selects it in that shot, so check the replacement warning first.

Use **Preview impact** before a broad change. Review the affected shots and scenes, then return to the draft and save if you want those changes. Changes to sequence timing, actions, continuity or transitions can invalidate direction reviews in other shots. Readiness links to those outdated reviews. For music projects, check the current song markers that would land on a different shot or beyond the last cut. Saving checks the submitted revision again. If you edit after previewing, preview again to refresh the result.

In the lab, open **Plans & handoffs → Refine the plan**. Paste a revision of the downloaded plan JSON and choose **Preview impact**. Expand rows to compare the saved and proposed values. Check individual project fields and whole shots, then choose **Preview selection**. Check how many shot starts would shift, even when the total runtime stays the same. **Apply checked changes** saves just that preview in one revision. Expand **Edit original plan JSON** to change the source and rebuild the full preview. A plan can update each existing shot ID once. It cannot reorder shots, choose media or switch project modes.

If a second window saves while you are editing a shot in the lab, **Review your draft** shows all differences with the saved brief, including fields that changed in the other window. Choose **Use saved** or **Keep draft** for each one. **Prepare reviewed draft** updates only the form. Check the result and choose **Save shot brief** to commit your changes. Another intervening save will prompt you to review again. This comparison is available while the same shot still exists.

The same recovery is available in **Brief & appearance** for project fields, including lyrics, music mode, format and episode budget. Review every difference before choosing **Save project**. Selecting the saved lyrics preserves their original line breaks.

A conflict in **Save lyrics** opens the full project brief to compare lyrics and music mode. For a plan that was previewed before another save, choose **Compare against the latest save**, then **Compare with revision**. The fresh comparison starts with every proposal unchecked. Review and preview your selection again before applying.

### Read-only inspection

Choose **Inspect** from **Storyboard Desk Tools.command** and select a workspace folder. Storyboard, Readiness, Episode map, Scene audio, Review sequence, Music & lyrics, Song sections, Media Library, References and Exports are available without starting background workers or taking the writer lock. Refresh to see newly saved revisions. All edits are disabled and the inspector cannot make paid requests. A warning identifies unreadable projects. Their files remain in place.

In **References**, search by filename, link, title or note. Open a thumbnail to see the original. Choose **Compare with a shot** to see a reference beside the shot’s selected starter. Switch shots, drag the **Split view** divider or zoom to check details. Comparisons leave starter choices and approvals alone. External links open only when you choose them.

Open **Scene audio** or choose a scene under **Locked performances** in Readiness. Select **Set cue** beside a line, then **Play from cue** on each saved take to compare the same moment. Scene seconds count only shots in this scene, including return visits. The inspector shows lock changes and short takes. It has no recording, upload or locking controls.

Choose **All projects · Overview** in the sidebar to compare saved revisions. The counters filter projects by footage gaps, starter approvals, outdated direction, song and scene audio, open items and full shot coverage. **Song & scene audio** finds missing masters, incomplete or overlapping section plans and scenes without a current lock. Follow a count in a project row to see those shots or expand its open items. Full shot coverage means every selected clip has enough measured time. Use **Readiness** to check the actual files, song sections and locked performances before exporting. The overview reads projects individually, so a save during the scan may appear on the next refresh.

Overview starts with the most recent save. Sort by title, number of footage gaps or open items. **Find in this list** filters titles in the current group. Type several words in any order, press Enter to focus the first result, or Escape to clear. Identical titles show project IDs. With six or more boards, **Find a project** in the sidebar searches all project links while you work. Both searches stay in the tab.

Choose **Estimate copy sizes** to see the largest projects first, with separate figures for trial copies, exports, project checkpoints and the entire workspace. The estimate counts file sizes without verifying contents. It also shows free space for temporary files when available. Leave extra room for ZIP overhead and a second copy if downloading to the same drive. If files change during measurement, wait for saves to finish and measure again.

On a narrow screen, choose **All views** beside the project tabs to see every available view. The current view is highlighted. **Close** or Escape returns to the tab strip.

### Check a release before delivery

In **Exports**, the newest files appear first. Choose **Verify ZIP** beside a release to check the picture, audio, caption and artwork files listed in its manifest. Use option **8** in **Storyboard Desk Tools.command** for an exported release ZIP stored elsewhere. Both checks read the archive in place. They confirm that its contents match its own manifest. They cannot confirm who made it or whether it is the latest edit. Check the version, picture and sound before delivery.

Choose **Readiness → Check source files → Verify contents** separately to check masters stored in the project. A release ZIP can remain intact even if its source files were damaged after export.

### Try a saved project while the editor stays open

Choose **7** in **Storyboard Desk Tools.command**. Select your workspace folder, then choose a project number in Terminal. The tool reads the saved board and copies its media to a private temporary folder. It verifies the copy, checks for changes during copying and shows the starting revision in the lab. If the board changes during the copy, try again after the save finishes. A warning about a missing or changed file in the original also appears in the lab. Open **Readiness** to check the affected sources.

The trial includes `project.json` and the project's `media` folder. Allow enough space for both. Unsaved drafts, exports, provider queues, workspace records and other projects stay behind. Edits in either window remain separate. The lab does not sync edits to the original. Temporary files may expire.

To keep an experiment, save the changes you want and open **Keep this project → Download project ZIP** in the lab banner. The ZIP contains that saved revision, its media and any exports created in the trial. Auditions and unsaved form edits stay in the browser. Allow space for the download and a temporary copy. The lab verifies the ZIP first. A filename ending in `-needs-review.zip` means the board already had source issues. Check it with Tools option **3**. Keep the ZIP private and reopen with **6** to start another independent trial.

Choose **Review trial changes** in the lab banner to compare the opening revision with your saved edits. You can follow changed shots to their briefs and takes, check timing and approvals, and **Download report** to keep a text summary. This comparison uses the starting copy held in memory. Later saves in the original editor do not change it. The comparison ends when the lab closes.

With the same master recording, the trial and checkpoint reports show added, removed and retimed cues. A shot number and offset show how a cue moved relative to picture, even when the song time stayed fixed. The trial links to the current cue editor. Cue rows omit the lyric text. Project, shot, file and section names can still contain private material. A change of master is reported separately because each recording has its own cue list.

If you change a shot brief in a single-project trial, open the shot and expand **Compare opening brief**. Select the opening values you want to try. **Preview selected fields** shows their impact and puts them in a draft alongside the other saved trial fields. Check it before choosing **Save shot brief**. This uses the revision copied at launch, even if someone keeps working in the original editor.

### Recover media in a separate copy

Choose **10** in **Storyboard Desk Tools.command**. Search this project's media alone, or add a checkpoint ZIP. Choose the workspace and enter the project number in Terminal. You can leave the original editor open. The lab copies the current saved revision and its media first. An optional checkpoint is fully verified and must contain the same project.

The tool looks for misplaced, missing or damaged files with a recorded SHA-256 checksum. It prefers exact matches in the project copy, then checks the same project's media in the ZIP. Different filenames are fine. Conflicting records, unknown checksums or missing matches stay unresolved. The temporary folder keeps any damaged copies it sets aside in a separate `held` directory. Neither the workspace nor the ZIP is changed.

Open **Review trial changes** to download individual recovered files and a text report. Each download checks the contents again. **Readiness → Verify contents** shows what still needs attention. Use **Keep this project** to download the recovered board and media. The separate `held` folder stays in the temporary directory. The lab never merges changes back. Keep your original backups.

### Checkpoints

**Save one project without closing the editor.** Choose **11** in **Storyboard Desk Tools.command**. Select the workspace, choose a new ZIP outside it and enter a project number in Terminal. To save a trial, select the temporary workspace printed by that lab. The ZIP contains the saved board, its media and its exports. It leaves out other boards, worker queues and workspace settings. Wait for **Verified project checkpoint**. If a save interrupts copying, try again after saving. Keep this unencrypted ZIP private.

Use **6** to open an independent trial from the ZIP or **5** to restore it into a new folder. **9** compares a single-project ZIP only with that project in the chosen workspace. For **4**, use two ZIPs of the same project or two full workspace checkpoints.

Choose **9** in **Storyboard Desk Tools.command** to compare a checkpoint with your saved workspace while the editor stays open. Pick the ZIP, then the data folder. Terminal lists changes since that checkpoint, including changed shots, approvals, timing, files and folders. The comparison reads all files and can take time on a large workspace. It skips runtime files and locks. If a save interrupts the scan, try again after saving finishes. Unsaved drafts are outside the comparison. No files are restored.

To try the updated editor on your own material, choose **Try edits on a temporary copy of a checkpoint**. The lab verifies the ZIP and extracts it into a fresh private folder. Each launch starts again from the archive. The lab blocks provider calls and leaves the ZIP and original data folder unchanged. Allow enough free space for the extracted files. Keep any work you want by making a new checkpoint of the temporary folder after closing the lab.

Close the workspace before choosing **Create a checkpoint**. Choose a new ZIP outside the data directory. Leave enough space for a full copy of the files. Use **Verify** to check the ZIP later. **Compare** verifies both ZIPs and shows changes in project settings, shot order, duration, take selection and starter approvals, followed by a list of changed files. Choose the older ZIP first. A project with unreadable JSON still appears in the file list. **Restore** requires a new folder outside an existing workspace. If restoration is interrupted, keep the original ZIP and use another new folder. Inspect the restored copy before choosing it as a working location.

Terminal shows the size and progress of each stage for transfers of 16 MiB or more. Press **Control-C** to cancel. Wait for confirmation after verification before using a new ZIP. If **5** stops during extraction, the new folder can contain incomplete files. Leave it aside and restore into another new folder.

The tool checks available space for the file contents before copying. Leave room for ZIP and filesystem overhead too. Checkpoints preserve empty project folders. If you see a warning about the original workspace, the ZIP may be intact even though a board or source file needs attention. Keep previous backups. Use **Check source files** on a read-only inspection of the restored folder to locate the affected takes.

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

Before replacing a recording, check the current song’s cue and section counts. Importing a different WAV keeps the old file, cues and section ranges in **Soundtrack versions**. The cue and section lists follow the exact source file. Saved project lyrics and board timings stay in place. Read-only inspection shows every version under **Music & lyrics**.

In a lab music project, expand the earlier recording in **Soundtrack versions** and choose **Preview as current WAV**. Listen to each recording and compare planned shot coverage, cue counts and section timing. **Use this saved WAV** verifies both files and moves the current version into history without copying audio. Each recording keeps its own timing data. **Undo soundtrack switch** restores the prior order if this was the latest save. If a file fails verification, check the sources in Readiness before trying again.

Import your clips and attach your song. Open **Song sections**. Use **Add a song section** to name a section such as Chorus 1 or **Split a time range into portions** to make working portions you can label later. You supply the boundaries.

Choose a section to open its ranges. **Edit range or order** lets you adjust a source, move it or remove it. Edits return to that section. **View source take** opens the corresponding library card. If you replace the soundtrack, older sections remain available for reference. Only sections matching the current song appear in the library's collection menus.

Expand **Collect for a song section** in the Media Library. **Collect in coverage bin** saves alternatives. **Append to rough assembly** adds a range to the cut. You can adjust each preferred range, angle, musical tag and notes. Reserve a clip to keep it exclusive to one section.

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
