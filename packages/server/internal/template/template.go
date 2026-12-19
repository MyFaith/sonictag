package template

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/MyFaith/sonictag/packages/server/internal/models"
)

var (
	illegalCharsRe = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1F]`)
	multiSpaceRe   = regexp.MustCompile(`\s+`)
	varTokenRe     = regexp.MustCompile(`\{([a-zA-Z0-9_]+)\}`)
)

func SanitizePathSegment(input, fallback string) string {
	replaced := illegalCharsRe.ReplaceAllString(input, "_")
	collapsed := multiSpaceRe.ReplaceAllString(replaced, " ")
	trimmed := strings.TrimSpace(strings.Trim(collapsed, "."))
	if trimmed == "" || trimmed == "." || trimmed == ".." {
		return fallback
	}
	runes := []rune(trimmed)
	if len(runes) > 180 {
		return string(runes[:180])
	}
	return trimmed
}

func buildVariableMap(meta models.TrackMetadata, ext string) map[string]string {
	artist := strings.TrimSpace(models.DerefStr(meta.Artist))
	if artist == "" {
		artist = "Unknown Artist"
	}
	albumArtist := strings.TrimSpace(models.DerefStr(meta.AlbumArtist))
	if albumArtist == "" {
		albumArtist = artist
	}
	album := strings.TrimSpace(models.DerefStr(meta.Album))
	if album == "" {
		album = "Unknown Album"
	}
	title := strings.TrimSpace(models.DerefStr(meta.Title))
	if title == "" {
		title = "Unknown Title"
	}
	year := "0000"
	if meta.Year != nil && *meta.Year != 0 {
		year = fmt.Sprintf("%d", *meta.Year)
	}
	trackNum := 1
	if meta.TrackNumber != nil && *meta.TrackNumber > 0 {
		trackNum = *meta.TrackNumber
	}
	discNum := 1
	if meta.DiscNumber != nil && *meta.DiscNumber > 0 {
		discNum = *meta.DiscNumber
	}
	genre := strings.TrimSpace(models.DerefStr(meta.Genre))
	if genre == "" {
		genre = "Unknown Genre"
	}
	cleanExt := strings.ToUpper(strings.TrimPrefix(ext, "."))
	if cleanExt == "" {
		cleanExt = "AUDIO"
	}

	totalDiscs := 0
	if meta.TotalDiscs != nil {
		totalDiscs = *meta.TotalDiscs
	}
	isMultiDisc := totalDiscs > 1 || discNum > 1

	discPrefix := ""
	discDir := ""
	if isMultiDisc {
		discPrefix = fmt.Sprintf("%d-", discNum)
		discDir = fmt.Sprintf("CD%d", discNum)
	}

	return map[string]string{
		"albumArtist": albumArtist,
		"artist":      artist,
		"album":       album,
		"title":       title,
		"year":        year,
		"track":       fmt.Sprintf("%d", trackNum),
		"track2":      fmt.Sprintf("%02d", trackNum),
		"disc":        fmt.Sprintf("%d", discNum),
		"discPrefix":  discPrefix,
		"discDir":     discDir,
		"genre":       genre,
		"format":      cleanExt,
	}
}

func replaceVariables(tpl string, vars map[string]string) string {
	return varTokenRe.ReplaceAllStringFunc(tpl, func(token string) string {
		key := token[1 : len(token)-1]
		if val, ok := vars[key]; ok && val != "" {
			return SanitizePathSegment(val, "Unknown")
		}
		return ""
	})
}

func RenderPathTemplate(pathTemplate string, meta models.TrackMetadata, ext string) models.RenderedTargetPath {
	vars := buildVariableMap(meta, ext)
	normalizedExt := strings.ToLower(ext)
	if !strings.HasPrefix(normalizedExt, ".") {
		normalizedExt = "." + normalizedExt
	}

	tpl := pathTemplate
	if strings.TrimSpace(tpl) == "" {
		tpl = models.DefaultPathTemplate
	}

	parts := strings.FieldsFunc(tpl, func(r rune) bool { return r == '/' || r == '\\' })
	rawSegments := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			rawSegments = append(rawSegments, t)
		}
	}
	if len(rawSegments) == 0 {
		rawSegments = strings.Split(models.DefaultPathTemplate, "/")
	}

	rawFolderSegs := rawSegments[:len(rawSegments)-1]
	rawFileSeg := rawSegments[len(rawSegments)-1]

	folderSegments := make([]string, 0, len(rawFolderSegs))
	for _, seg := range rawFolderSegs {
		replaced := strings.TrimSpace(replaceVariables(seg, vars))
		if replaced != "" {
			folderSegments = append(folderSegments, SanitizePathSegment(replaced, "Unknown"))
		}
	}

	rawFile := replaceVariables(rawFileSeg, vars)
	titleFallback := SanitizePathSegment(vars["title"], "track")
	safeBase := SanitizePathSegment(rawFile, titleFallback)
	fileName := safeBase + normalizedExt

	allParts := make([]string, 0, len(folderSegments)+1)
	allParts = append(allParts, folderSegments...)
	allParts = append(allParts, fileName)

	return models.RenderedTargetPath{
		FolderSegments: folderSegments,
		FileName:       fileName,
		RelativePath:   strings.Join(allParts, "/"),
	}
}
