package pathmeta

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/MyFaith/sonictag/packages/server/internal/models"
)

var (
	discSubdirRe        = regexp.MustCompile(`(?i)^(?:cd|disc|disk)\s*0*(\d+)(?:\s*[-–_].*)?$`)
	trailingFormatRe    = regexp.MustCompile(`(?i)\s+(?:flac|wav|ape|dsd|sacd|alac|aac|ogg|opus|mp3|lossless|hi-res|24bit|16bit|24-\d{2,3}|320k|web|vinyl)+$`)
	bracketTagRe        = regexp.MustCompile(`(?i)\s*[\[(【（][^\]\)】）]*(?:flac|wav|mp3|alac|ape|dsd|sacd|aac|ogg|opus|lossless|hi-res|24bit|16bit|web|cd|vinyl|\d{4})[^\]\)】）]*[\])】）]`)
	placeholderTitleRe  = regexp.MustCompile(`(?i)^(?:(?:audio\s*)?track\s*0*\d*|音轨\s*0*\d*|曲目\s*0*\d*|第\s*\d+\s*首|未知标题|未知曲目|unknown(?:\s+title)?|untitled|no\s*title)$`)
	placeholderArtistRe = regexp.MustCompile(`(?i)^(?:未知艺术家|未知歌手|未知艺人|未知|佚名|unknown(?:\s+artist)?|no\s*artist)$`)
	placeholderAlbumRe  = regexp.MustCompile(`(?i)^(?:未知标题|未知专辑|未知|unknown(?:\s+album)?|untitled|no\s*album)$`)
	discTrackRe         = regexp.MustCompile(`^(\d{1,2})[-.](\d{1,2})\s*[-._\s]\s*(.+)$`)
	trackPrefixRe       = regexp.MustCompile(`^(\d{1,2})\s*[-._\s]\s*(.+)$`)
	dashSplitRe         = regexp.MustCompile(`\s+-\s+`)
	bracketYearRe       = regexp.MustCompile(`[\[(【（](\d{4})[\])】）]`)
)

func IsPlaceholderTitle(value *string) bool {
	trimmed := strings.TrimSpace(models.DerefStr(value))
	return trimmed == "" || placeholderTitleRe.MatchString(trimmed)
}

func IsPlaceholderArtist(value *string) bool {
	trimmed := strings.TrimSpace(models.DerefStr(value))
	return trimmed == "" || placeholderArtistRe.MatchString(trimmed)
}

func IsPlaceholderAlbum(value *string) bool {
	trimmed := strings.TrimSpace(models.DerefStr(value))
	return trimmed == "" || placeholderAlbumRe.MatchString(trimmed) || IsDiscSubdir(trimmed)
}

func ParseDiscSubdir(name string) (int, bool) {
	m := discSubdirRe.FindStringSubmatch(strings.TrimSpace(name))
	if len(m) < 2 {
		return 0, false
	}
	num, err := strconv.Atoi(m[1])
	if err != nil || num <= 0 {
		return 0, false
	}
	return num, true
}

func IsDiscSubdir(name string) bool {
	_, ok := ParseDiscSubdir(name)
	return ok
}

type ParsedFileName struct {
	Title       string
	Artist      *string
	TrackNumber *int
	DiscNumber  *int
}

func ParseTitleFromFileName(fileName string) ParsedFileName {
	base := filepath.Base(fileName)
	ext := filepath.Ext(base)
	baseName := strings.TrimSpace(strings.TrimSuffix(base, ext))
	if baseName == "" {
		baseName = strings.TrimSpace(fileName)
	}

	var discNum, trackNum *int
	cleaned := baseName
	if m := discTrackRe.FindStringSubmatch(cleaned); len(m) >= 4 {
		if d, err := strconv.Atoi(m[1]); err == nil {
			discNum = &d
		}
		if t, err := strconv.Atoi(m[2]); err == nil {
			trackNum = &t
		}
		cleaned = strings.TrimSpace(m[3])
	} else if m := trackPrefixRe.FindStringSubmatch(cleaned); len(m) >= 3 {
		if t, err := strconv.Atoi(m[1]); err == nil {
			trackNum = &t
		}
		cleaned = strings.TrimSpace(m[2])
	}

	var artist *string
	title := cleaned
	parts := dashSplitRe.Split(cleaned, -1)
	if len(parts) >= 2 {
		a := strings.TrimSpace(parts[0])
		if a != "" {
			artist = &a
		}
		title = strings.TrimSpace(strings.Join(parts[1:], " - "))
	}
	if title == "" {
		title = baseName
	}

	return ParsedFileName{
		Title:       title,
		Artist:      artist,
		TrackNumber: trackNum,
		DiscNumber:  discNum,
	}
}

type EffectiveQueryMeta struct {
	Title  string
	Artist *string
	Album  *string
}

func ResolveEffectiveQueryMeta(relativePath, fileName string, orig models.TrackMetadata) EffectiveQueryMeta {
	fromFile := ParseTitleFromFileName(fileName)
	title := fromFile.Title
	if !IsPlaceholderTitle(orig.Title) {
		title = strings.TrimSpace(*orig.Title)
	}
	var artist *string
	if !IsPlaceholderArtist(orig.Artist) {
		a := strings.TrimSpace(*orig.Artist)
		artist = &a
	} else if fromFile.Artist != nil {
		artist = fromFile.Artist
	} else {
		artist = InferArtistFromRelativePath(relativePath)
	}
	var album *string
	if !IsPlaceholderAlbum(orig.Album) {
		alb := strings.TrimSpace(*orig.Album)
		album = &alb
	} else {
		album = InferAlbumFromRelativePath(relativePath)
	}
	return EffectiveQueryMeta{
		Title:  title,
		Artist: artist,
		Album:  album,
	}
}

func cleanFolderName(folder string) (string, *int) {
	var year *int
	if m := bracketYearRe.FindStringSubmatch(folder); len(m) >= 2 {
		if y, err := strconv.Atoi(m[1]); err == nil && y >= 1900 && y <= 2099 {
			year = &y
		}
	}
	cleaned := strings.TrimSpace(bracketTagRe.ReplaceAllString(folder, ""))
	for {
		next := strings.TrimSpace(trailingFormatRe.ReplaceAllString(cleaned, ""))
		if next == cleaned {
			break
		}
		cleaned = next
	}
	return cleaned, year
}

func splitArtistAlbumFolder(folder string) (*string, *string, *int) {
	cleaned, year := cleanFolderName(folder)
	if idx := strings.Index(cleaned, " - "); idx > 0 && idx < len(cleaned)-3 {
		a := strings.TrimSpace(cleaned[:idx])
		alb := strings.TrimSpace(cleaned[idx+3:])
		var ap, albp *string
		if a != "" {
			ap = &a
		}
		if alb != "" {
			albp = &alb
		}
		return ap, albp, year
	}
	var albp *string
	if cleaned != "" {
		albp = &cleaned
	}
	return nil, albp, year
}

func PosixDirname(rel string) string {
	normalized := strings.ReplaceAll(rel, "\\", "/")
	idx := strings.LastIndex(normalized, "/")
	if idx < 0 {
		return "."
	}
	if idx == 0 {
		return "/"
	}
	return normalized[:idx]
}

func splitNonEmpty(s string) []string {
	parts := strings.Split(s, "/")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func InferAlbumFromRelativePath(relativePath string) *string {
	dir := PosixDirname(relativePath)
	if dir == "" || dir == "." {
		return nil
	}
	segs := splitNonEmpty(dir)
	if len(segs) == 0 {
		return nil
	}
	folder := segs[len(segs)-1]
	if IsDiscSubdir(folder) {
		if len(segs) < 2 {
			return nil
		}
		folder = segs[len(segs)-2]
	}
	_, alb, _ := splitArtistAlbumFolder(folder)
	return alb
}

func InferArtistFromRelativePath(relativePath string) *string {
	dir := PosixDirname(relativePath)
	if dir == "" || dir == "." {
		return nil
	}
	segs := splitNonEmpty(dir)
	if len(segs) == 0 {
		return nil
	}
	albumIdx := len(segs) - 1
	if IsDiscSubdir(segs[albumIdx]) {
		if albumIdx < 1 {
			return nil
		}
		albumIdx--
	}
	if a, _, _ := splitArtistAlbumFolder(segs[albumIdx]); a != nil {
		return a
	}
	if albumIdx >= 1 {
		parent, _ := cleanFolderName(segs[albumIdx-1])
		if parent != "" && !IsDiscSubdir(parent) {
			return &parent
		}
	}
	return nil
}

func ParseMetadataFromPath(filePath, sourceDir string) models.TrackMetadata {
	fileName := filepath.Base(filePath)
	parsedFN := ParseTitleFromFileName(fileName)

	relPath := filePath
	if rel, err := filepath.Rel(sourceDir, filePath); err == nil {
		relPath = rel
	}
	relPath = strings.ReplaceAll(relPath, "\\", "/")
	relDir := PosixDirname(relPath)

	var dirParts []string
	if relDir != "." {
		dirParts = splitNonEmpty(relDir)
	}

	discNum := parsedFN.DiscNumber
	artist := parsedFN.Artist

	albumIdx := len(dirParts) - 1
	if albumIdx >= 0 {
		if dirDisc, ok := ParseDiscSubdir(dirParts[albumIdx]); ok {
			if discNum == nil {
				discNum = &dirDisc
			}
			albumIdx--
		}
	}

	var album *string
	var year *int
	if albumIdx >= 0 {
		folderArtist, folderAlbum, folderYear := splitArtistAlbumFolder(dirParts[albumIdx])
		album = folderAlbum
		year = folderYear
		if artist == nil {
			artist = folderArtist
		}
		if artist == nil && albumIdx >= 1 {
			parentArtist, _ := cleanFolderName(dirParts[albumIdx-1])
			if parentArtist != "" && !IsDiscSubdir(parentArtist) {
				artist = &parentArtist
			}
		}
	}

	title := parsedFN.Title
	return models.TrackMetadata{
		Title:       &title,
		Artist:      artist,
		Album:       album,
		Year:        year,
		TrackNumber: parsedFN.TrackNumber,
		DiscNumber:  discNum,
	}
}
