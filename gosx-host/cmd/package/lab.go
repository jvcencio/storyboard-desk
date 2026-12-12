package main

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const labGuide = `STORYBOARD LAB FOR MAC

Extract the whole folder and keep its contents together. The two commands
run a separate local app. The browser opens on a new loopback port. Close
its tab and press Control-C in Terminal to stop the app. For a URL
without opening a tab, run ./Start\ Storyboard\ Lab.command -no-open
from the extracted folder in Terminal.

Start Storyboard Lab.command

Every launch creates a new example called Crossing at Dawn in a temporary
folder. The lab never uses your default project directory. Provider calls
and local image generation are disabled. If FFmpeg with libx264 is on your
PATH, the example includes two short clips. The launchers also check
/opt/homebrew/bin and /usr/local/bin. You can also import your own.

Save edits before leaving. Keep this project in the lab banner downloads
a verified ZIP of the saved board, its media and any exports. Drafts
and browser auditions stay in the tab. If the name ends in -needs-review,
check the original source issues with Tools option 3. Use 6 to try the
ZIP again. Keep it private. Allow space for two copies while downloading.

On Crossing at Dawn, choose Compare two songs under Try the sample.
Choose Apply to B. Follow the link to Play A then B and press the
button to hear the same shot with both recordings. Draft a Suno
brief opens the tempo tools without connecting to a service.

Try Compact list on the board. Search for #030 or a word in a shot.
Select Edit shot, then use Previous, Next or Show card in the shot brief.

1. Open Readiness. Click a shot count to filter, a title to open a brief,
   or a status to inspect a take. Check source files is optional.
   You can cancel the scan. If a selected file has an issue, check
   the warning on its shot. Download findings CSV saves the list.
   If you see open items, expand the list for requests and cut findings.
2. In Media Library, try Whole project, Apply filters and Contact sheet.
   After choosing a file, Check for an existing copy can find it by
   contents even if it has a different name.
   Open a take, pin it and compare a second one. Two videos share playback.
   For two stills, try Split view and drag across the image.
   In References, choose Compare with a shot under Cool river light.
   Choose 030 and Compare to check the palette against its starter.
3. Change the look in Brief & appearance and use Preview impact to see
   which shots would need attention. Preview leaves the draft unsaved.
   If a second window saves while editing a brief, Review your draft
   lets you choose each changed field. Save the result when ready.
   In Plans & handoffs, preview a revised plan. Choose project fields
   and shots, then Preview selection before applying checked changes.
4. In Readiness, try filtering by scene and downloading the shot list.
   Shots with selected clips can skip starter images. A selected starter
   still needs its own review. Short clips shows gaps of 1 ms or more.
   Smaller differences appear in the coverage summary and shot list.
   Find footage for gaps checks for same-shot options and longer trims.
   Open a suggestion, try Fit to shot and Play range before saving.
   Review from here jumps to a shot. Use the slider to check cut points.
   Printable storyboard saves an offline HTML file with small pictures
   and timings. Open it in your browser to print or save a PDF. Review
   the content first and turn off browser headers to hide local paths.
   In a shot brief or Episode map, choose Adjust next cut to move the
   boundary with the next shot. Preview before saving. Try Play saved
   cut and Play proposed cut. Later shots stay in sync. Undo cut is
   available until the next save on this board.

5. Open Song auditions and Try two example tracks. Select B and choose
   the Chorus cue. Expand Match a song moment to a cut, select shot 030
   and click Match cut. Switch to A. Both choruses now start on shot 030.
   Play A then B repeats the same shot using each track’s own start time.
   Loop this shot repeats one take. Stop to return to your playhead.
   With unadjusted tracks, open Compare cue timing across A and B,
   pick Chorus and preview a start for B. Check which other cues line
   up. Apply to B to try it, or use Undo alignment to go back.
   Use Pair unmatched cues if both takes repeat a name or label
   the same moment differently. Pick the exact time on each side.
   Save or resume an A/B comparison keeps a local JSON file with both
   timing sheets and pairs. Keep each recording separately. Open the
   JSON and load the matching audio on each side to restore timings.
   With measured footage, turn on Play selected clips. The song continues
   across gaps. Clips play muted within their trims.
   The lab synthesizes these examples locally. Clear both slots when done.
   Try Find a tempo and draft a Suno brief. Load an 80 BPM click track
   and press play. All five cuts match bar starts. For a change at six
   seconds, pick shot 030. Only timing and the sound you type are in
   the brief. Check actual recordings by ear.
   Open Check song compatibility before downloading and choose Try a
   sample comparison. Expand a take to check its timing against each
   shot. Switch to As supplied to see the effect of locking one cue.
   Use a timing CSV or saved comparison to check your own recordings.
6. In Song auditions, try a pair of local WAV or MP3 files. Jump to a
   shot and switch takes. Set a separate picture start on each take.
   On a lab copy with a master, choose Readiness → Audition current master.
   It opens paused in A with saved cues and available clips. Try another
   version in B. The lab flags identical files when both hashes match.
   If the project has saved soundtracks, choose Use a saved recording to
   try a current or earlier WAV with its own cue and section starts.
   To bring an earlier WAV back, open Music & lyrics and expand its
   entry under Soundtrack versions. Choose Preview as current WAV.
   Check the timing before switching. Undo is available until the
   next save. The lab keeps both files and verifies them first.
   Paste cues like "3.250 | Chorus", one per line, or choose Mark cue.
   Open Waveform to see picture cuts above and song cues below.
   Pick a cue, nudge the playhead and try Move cue to playhead or Undo move.
   To correct a whole group, pick All cues in this take or This cue
   and later cues. Check the preview before choosing Shift cues.
   Pick a cue and use Match a song moment to a cut to line up a shot.
   Download CSV before leaving. Open the same recording later and use
   Open a cue sheet or timing file to restore the offset and markers.
   For LRC lyrics or plain SRT and WebVTT captions, use times measured
   from the start of the recording. Review proposed cues and shot
   positions. Only caption starts and text carry over. Undo timing
   import is available before the next file, edit or take change.
   Draft captions from these cues can make an SRT or WebVTT file
   starting at the picture or song. Review estimated end times and
   remove any labels that are not intended for viewers.
   Files up to 64 MiB can include an audio fingerprint in the CSV.
   Audio matches means the recording has the same bytes. For older
   sheets and downloads without a fingerprint, check by ear.
   For an MP3 up to six minutes and 64 MiB, Make a working WAV gives
   you a PCM copy and a matching CSV. Download before switching takes.
   Keep the name unchanged and check cues by ear. Use an original WAV
   when available. Converting the MP3 cannot restore lost detail.
   With the current saved WAV, Preview new cues in lab opens a separate
   tab. Choose which new markers to keep and add them in one revision.
   Existing cues and song sections keep their timings.
   In Music & lyrics, search for a cue by label or time and click to
   listen. Edit lets you Set start and Set end from the playhead.
   Listen to draft before choosing Save cue. Earlier WAVs stay read-only.
   Get timings from Suno offers a generic request to copy into
   a separate assistant with the official Suno connector. No sign-in
   or external service is required for local listening.
7. In Plan a new storyboard from this take, preview the shot list.
   Choose Play plan to follow the timing. Click a shot number to
   listen from that cut. Press Escape to stop.
   Take shot timings to an editor offers a CSV and a shot-number
   subtitle guide. Lay the SRT over the song from zero to see cuts.
   To start from an instrumental, choose Musical bars. For sample B,
   try a first downbeat of 1.500 seconds and 80 BPM in 4/4. Or pause
   at 13.500 seconds and choose Measure four bars. Bar markers stay
   separate from the lyric cues in this audition.
   Download a template to keep it, or create a new lab board in a
   separate tab. Audio stays out of the template. Cue text is optional.
   To keep the recording as well, choose Include a WAV and cue times,
   check the filename and click Copy WAV and create new lab board.
   Use an example, a local PCM WAV up to 64 MiB or a prepared working
   WAV. Cue labels are optional. This puts a copy in the temporary lab.
   Choose Keep this project on the new board to take a ZIP with you.

Storyboard Desk Tools.command

Choose 1 to inspect an existing workspace while leaving the editor open.
Choose the data folder containing the projects. Inspection only reads saved
versions. Open All projects · Overview to compare saved boards and
follow links to footage gaps or pending work. Refresh to see a newer save.
Estimate copy sizes lists trials, exports and checkpoints by project.
Leave extra room for a temporary ZIP when downloading to the same drive.
In Scene audio, set a cue beside a line and play different takes from it.
For songs, choose a section name in Readiness to see preferred footage,
gaps and the rough assembly.
Without sections, Overview checks the song against the full board length.
With a section plan it checks for gaps and overlaps. Song & scene audio
also finds missing masters and scenes awaiting a lock. Choose Plan sections
beside a gap to split it at selected saved cues. Listen before saving.
Undo last section edit can reverse the whole group.
Previewing a saved range leaves the timing and original files alone.
In Readiness, Check source files and Verify contents can reveal identical
copies. Open Identical contents for paths and take links. Nothing is
removed, and intentional versions can have their own trims and approvals.
Exports lists saved downloads, latest first. Verify ZIP checks a release
against its own manifest. Use 8 to check a release stored elsewhere.
This reads the ZIP without extracting it. Check the version before delivery.
Use 3 for a workspace checkpoint instead.

Choose 9 to compare a verified checkpoint with current saved files while
the editor stays open. This reads the full ZIP and workspace. Changes
are relative to the ZIP. If the workspace changes during the scan, wait
for saving to finish and try again. No files are restored.

Choose 7 to try an edit on one saved project. Leave the editor open,
choose the workspace folder and enter a project number in Terminal.
Only the saved board and its media folder are copied. If a save interrupts
the copy, try again when the save finishes. The trial never syncs back.
Exports, settings, account records and pending jobs stay in the original.
Choose Review trial changes in the lab banner to compare your saved edits
with the starting revision. Download report saves a text summary.
For a changed shot, open Compare opening brief and select individual
fields. Preview selected fields prepares a draft. Check it before saving.

Choose 10 for a media recovery trial. Search the project's own media
or add a verified checkpoint ZIP. The lab keeps the latest saved board
and uses exact SHA-256 matches from the same project in a new trial.
Any damaged copies it sets aside stay under held in the temporary
folder. Review trial changes lets you download recovered files. Check
Readiness for unresolved issues. No changes go back to the original.

For a full workspace backup, first close the original editor. Use 2
to save a checkpoint ZIP outside the data folder. Use 6 to open a
temporary copy of that ZIP in the lab. The lab leaves the original and
the ZIP untouched. Each launch starts again. Temporary files can expire.
To keep one project while the editor or lab stays open, choose 11.
For a lab edit, select the temporary workspace printed in Terminal.
Choose a new ZIP outside the workspace and type the project number.
This saves the board, media and exports. Other projects, job queues
and unsaved drafts stay out. Wait for Verified project checkpoint.
If a save interrupts the copy, try again after saving. Use 6 to try
the ZIP or 9 to compare it with the same saved project. Use 4 with
two ZIPs of the same project or two full workspace checkpoints.

3 verifies a ZIP. 4 compares two ZIPs, older first. 5 restores a ZIP into
a new folder. Check available space and inspect the restored folder before
using it. Keep any older backups until you have checked the media.

Large transfers show progress by stage in Terminal. Press Control-C to
cancel. Wait for the final result before using any output. If 5 stops
mid-restore, ignore the partial folder and try again with a new name.

Checkpoints are unencrypted. Full backups include records, media, exports,
scouting data and generation receipts. Keep them private. The verification
report separates archive integrity from issues already present in a project.
An older file without a saved checksum cannot be verified against its original.
`

// Whitelist every member explicitly, even when the source or output folder
// also contains private workspace data or a regular production executable.
func packageLab(root, binary, dest string) error {
	file, e := os.CreateTemp(filepath.Dir(dest), ".lab-*.zip")
	if e != nil {
		return e
	}
	defer func() { file.Close(); os.Remove(file.Name()) }()
	archive := zip.NewWriter(file)
	member := func(name string, mode os.FileMode, src io.Reader) error {
		h := &zip.FileHeader{Name: "Storyboard Lab/" + name, Method: zip.Deflate, Modified: time.Now()}
		h.SetMode(mode)
		out, e := archive.CreateHeader(h)
		if e != nil {
			return e
		}
		_, e = io.Copy(out, src)
		return e
	}
	if e = member("Read Me.txt", 0644, strings.NewReader(labGuide)); e != nil {
		return e
	}
	for _, name := range []string{"Start Storyboard Lab.command", "Storyboard Desk Tools.command", "build/lab/storyboard-lab"} {
		path := filepath.Join(root, name)
		if name == "build/lab/storyboard-lab" {
			path = binary
		}
		info, e := os.Lstat(path)
		if e != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("expected a regular file %q", path)
		}
		src, e := os.Open(path)
		if e != nil {
			return e
		}
		e = member(name, 0755, src)
		src.Close()
		if e != nil {
			return e
		}
	}
	if e = archive.Close(); e != nil {
		return e
	}
	if e = file.Close(); e != nil {
		return e
	}
	if e = os.Rename(file.Name(), dest); e != nil {
		return e
	}
	fmt.Println("Built Storyboard Lab", dest)
	return nil
}
