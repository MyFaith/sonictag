package cue

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

type ParsedCueTrack struct {
	TrackNumber int
	Title       *string
	Artist      *string
	StartSec    float64
	EndSec      *float64
}

type ParsedSingleFileCue struct {
	CuePath     string
	AudioPath   string
	AlbumTitle  *string
	AlbumArtist *string
	Year        *int
	Genre       *string
	Tracks      []ParsedCueTrack
}

var (
	cueTimeRe   = regexp.MustCompile(`^(\d+):(\d{1,2}):(\d{1,2})$`)
	fileRe      = regexp.MustCompile(`(?i)^FILE\s+(?:"([^"]+)"|(\S+))\s+`)
	trackRe     = regexp.MustCompile(`(?i)^TRACK\s+(\d+)\s+AUDIO`)
	remDateRe   = regexp.MustCompile(`(?i)^REM\s+DATE\s+(.+)$`)
	yearRe      = regexp.MustCompile(`(19|20)\d{2}`)
	remGenreRe  = regexp.MustCompile(`(?i)^REM\s+GENRE\s+(.+)$`)
	titleRe     = regexp.MustCompile(`(?i)^TITLE\s+(.+)$`)
	performerRe = regexp.MustCompile(`(?i)^PERFORMER\s+(.+)$`)
	indexRe     = regexp.MustCompile(`(?i)^INDEX\s+(\d{2})\s+(\d+:\d{1,2}:\d{1,2})`)
)

func decodeCueBuffer(buf []byte) string {
	if len(buf) >= 3 && buf[0] == 0xEF && buf[1] == 0xBB && buf[2] == 0xBF {
		return string(buf[3:])
	}
	if len(buf) >= 2 && buf[0] == 0xFF && buf[1] == 0xFE {
		dec := unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM).NewDecoder()
		if out, err := io.ReadAll(transform.NewReader(bytes.NewReader(buf[2:]), dec)); err == nil {
			return string(out)
		}
	}
	if len(buf) >= 2 && buf[0] == 0xFE && buf[1] == 0xFF {
		dec := unicode.UTF16(unicode.BigEndian, unicode.IgnoreBOM).NewDecoder()
		if out, err := io.ReadAll(transform.NewReader(bytes.NewReader(buf[2:]), dec)); err == nil {
			return string(out)
		}
	}
	if utf8.Valid(buf) {
		return string(buf)
	}
	dec := simplifiedchinese.GB18030.NewDecoder()
	if out, err := io.ReadAll(transform.NewReader(bytes.NewReader(buf), dec)); err == nil {
		return string(out)
	}
	return string(buf)
}

func unquote(val string) string {
	trimmed := strings.TrimSpace(val)
	if len(trimmed) >= 2 && strings.HasPrefix(trimmed, `"`) && strings.HasSuffix(trimmed, `"`) {
		return strings.TrimSpace(trimmed[1 : len(trimmed)-1])
	}
	return trimmed
}

func ParseCueTime(timeStr string) (float64, bool) {
	m := cueTimeRe.FindStringSubmatch(strings.TrimSpace(timeStr))
	if len(m) < 4 {
		return 0, false
	}
	mins, err1 := strconv.ParseFloat(m[1], 64)
	secs, err2 := strconv.ParseFloat(m[2], 64)
	frames, err3 := strconv.ParseFloat(m[3], 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, false
	}
	return mins*60 + secs + frames/75.0, true
}

func resolveCueAudioFile(cuePath, referencedFile string) string {
	dir := filepath.Dir(cuePath)
	refName := filepath.Base(referencedFile)
	direct := filepath.Join(dir, refName)
	if info, err := os.Stat(direct); err == nil && !info.IsDir() {
		return direct
	}

	refBase := strings.TrimSuffix(refName, filepath.Ext(refName))
	cueBase := strings.TrimSuffix(filepath.Base(cuePath), filepath.Ext(cuePath))

	seen := map[string]struct{}{}
	bases := []string{}
	for _, b := range []string{refBase, cueBase} {
		if b != "" {
			if _, ok := seen[b]; !ok {
				seen[b] = struct{}{}
				bases = append(bases, b)
			}
		}
	}

	exts := []string{".wav", ".flac", ".ape", ".wv", ".alac", ".aiff", ".m4a"}
	for _, base := range bases {
		for _, ext := range exts {
			candidate := filepath.Join(dir, base+ext)
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				return candidate
			}
		}
	}
	return ""
}

type rawCueTrack struct {
	trackNumber int
	title       *string
	artist      *string
	index01     *float64
	index00     *float64
}

func ParseSingleFileCue(cuePath string) *ParsedSingleFileCue {
	buf, err := os.ReadFile(cuePath)
	if err != nil {
		return nil
	}
	text := decodeCueBuffer(buf)

	var (
		files       []string
		albumTitle  *string
		albumArtist *string
		year        *int
		genre       *string
		tracks      []rawCueTrack
	)

	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if m := fileRe.FindStringSubmatch(line); len(m) >= 3 {
			fname := strings.TrimSpace(m[1])
			if fname == "" {
				fname = strings.TrimSpace(m[2])
			}
			if fname != "" {
				files = append(files, fname)
			}
			continue
		}
		if m := trackRe.FindStringSubmatch(line); len(m) >= 2 {
			if num, err := strconv.Atoi(m[1]); err == nil {
				tracks = append(tracks, rawCueTrack{trackNumber: num})
			}
			continue
		}

		if len(tracks) > 0 {
			cur := &tracks[len(tracks)-1]
			if m := titleRe.FindStringSubmatch(line); len(m) >= 2 {
				if v := unquote(m[1]); v != "" {
					cur.title = &v
				}
			} else if m := performerRe.FindStringSubmatch(line); len(m) >= 2 {
				if v := unquote(m[1]); v != "" {
					cur.artist = &v
				}
			} else if m := indexRe.FindStringSubmatch(line); len(m) >= 3 {
				if sec, ok := ParseCueTime(m[2]); ok {
					s := sec
					if m[1] == "01" {
						cur.index01 = &s
					} else if m[1] == "00" {
						cur.index00 = &s
					}
				}
			}
		} else {
			if m := remDateRe.FindStringSubmatch(line); len(m) >= 2 {
				unq := unquote(m[1])
				if ym := yearRe.FindString(unq); ym != "" {
					if y, err := strconv.Atoi(ym); err == nil {
						year = &y
					}
				}
			} else if m := remGenreRe.FindStringSubmatch(line); len(m) >= 2 {
				if v := unquote(m[1]); v != "" {
					genre = &v
				}
			} else if m := titleRe.FindStringSubmatch(line); len(m) >= 2 {
				if v := unquote(m[1]); v != "" {
					albumTitle = &v
				}
			} else if m := performerRe.FindStringSubmatch(line); len(m) >= 2 {
				if v := unquote(m[1]); v != "" {
					albumArtist = &v
				}
			}
		}
	}

	if len(files) != 1 || len(tracks) < 2 {
		return nil
	}
	audioPath := resolveCueAudioFile(cuePath, files[0])
	if audioPath == "" {
		return nil
	}

	normalized := make([]ParsedCueTrack, 0, len(tracks))
	for i, t := range tracks {
		startSec := 0.0
		if t.index01 != nil {
			startSec = *t.index01
		} else if t.index00 != nil {
			startSec = *t.index00
		}
		var endSec *float64
		if i+1 < len(tracks) {
			next := tracks[i+1]
			if next.index01 != nil {
				v := *next.index01
				endSec = &v
			} else if next.index00 != nil {
				v := *next.index00
				endSec = &v
			}
		}
		artist := t.artist
		if artist == nil {
			artist = albumArtist
		}
		normalized = append(normalized, ParsedCueTrack{
			TrackNumber: t.trackNumber,
			Title:       t.title,
			Artist:      artist,
			StartSec:    startSec,
			EndSec:      endSec,
		})
	}

	return &ParsedSingleFileCue{
		CuePath:     cuePath,
		AudioPath:   audioPath,
		AlbumTitle:  albumTitle,
		AlbumArtist: albumArtist,
		Year:        year,
		Genre:       genre,
		Tracks:      normalized,
	}
}
