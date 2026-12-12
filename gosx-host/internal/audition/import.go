package audition

import (
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"
)

const MaxSheetBytes = 2 << 20

type TimingSheet struct {
	Text         string
	Count        int
	Offset       int64
	MatchedAudio bool
}

func audioHash(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// Only read song-relative markers and the picture offset. Historical shot
// numbers, titles and positions may no longer match today's board.
func ReadSheet(data, filename, track string, duration, currentOffset int64, fingerprint string) (TimingSheet, error) {
	var empty TimingSheet
	if len(data) > MaxSheetBytes || !utf8.ValidString(data) || strings.ContainsRune(data, 0) {
		return empty, fmt.Errorf("Choose a UTF-8 timing file up to 2 MB.")
	}
	data = strings.TrimPrefix(data, "\ufeff")
	offset := currentOffset
	matched := false
	if strings.HasSuffix(strings.ToLower(filename), ".csv") {
		r := csv.NewReader(strings.NewReader(data))
		first, err := r.Read()
		matched = slices.Equal(first, fingerprintHeader)
		if err != nil || !matched && !slices.Equal(first, header) {
			return empty, fmt.Errorf("Choose a cue sheet downloaded from Song auditions.")
		}
		var out strings.Builder
		for n := 1; ; n++ {
			row, err := r.Read()
			if err == io.EOF {
				break
			}
			if err != nil || n > 500 {
				return empty, fmt.Errorf("Check cue sheet row %d. Use up to 500 cues.", n+1)
			}
			length, ok := clock(row[9])
			if row[0] != quoted(track) || !ok || length != duration {
				return empty, fmt.Errorf("This sheet belongs to a different filename or track length. Choose the matching take.")
			}
			if matched {
				if !audioHash(fingerprint) {
					return empty, fmt.Errorf("Unable to verify this recording. Choose the matching audio file up to 64 MiB.")
				}
				if row[10] != fingerprint {
					return empty, fmt.Errorf("The audio differs from this cue sheet even though the name and length match. Choose the original recording.")
				}
			}
			start, ok := clock(row[1])
			if !ok || start >= duration || (n > 1 && start != offset) {
				return empty, fmt.Errorf("Check the picture start on row %d.", n+1)
			}
			offset = start
			at, ok := clock(row[2])
			label := row[3]
			if plain, found := strings.CutPrefix(label, "'"); found && quoted(plain) == label {
				label = plain
			}
			if !ok || strings.ContainsAny(label, "\r\n") {
				return empty, fmt.Errorf("Check the cue on row %d.", n+1)
			}
			if n > 1 {
				out.WriteByte('\n')
			}
			out.WriteString(Seconds(at) + " | " + label)
		}
		data = out.String()
	}
	cues, err := Parse(data, duration)
	if err != nil {
		return empty, err
	}
	if len(cues) == 0 {
		return empty, fmt.Errorf("No cues were found.")
	}
	return TimingSheet{Text: data, Count: len(cues), Offset: offset, MatchedAudio: matched}, nil
}
