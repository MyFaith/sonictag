package scraper

import (
	"encoding/base64"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/MyFaith/sonictag/packages/server/internal/chinese"
	"github.com/MyFaith/sonictag/packages/server/internal/models"
)

var (
	htmlNumEntityRe = regexp.MustCompile(`&#(\d+);`)
	medleySepRe     = regexp.MustCompile(`[+/×]`)
	medleySpacedRe  = regexp.MustCompile(`\s*[+/×]\s*`)
	artistSplitRe   = regexp.MustCompile(`\s*[/、,]\s*`)
)

func decodeHTMLEntities(input string) string {
	step1 := htmlNumEntityRe.ReplaceAllStringFunc(input, func(m string) string {
		numStr := m[2 : len(m)-1]
		if n, err := strconv.Atoi(numStr); err == nil && n > 0 {
			return string(rune(n))
		}
		return ""
	})
	r := strings.NewReplacer(
		"&apos;", "'",
		"&quot;", `"`,
		"&amp;", "&",
		"&lt;", "<",
		"&gt;", ">",
	)
	return r.Replace(step1)
}

func cleanLrc(raw string) string {
	cleaned := strings.TrimSpace(strings.TrimPrefix(decodeHTMLEntities(raw), "\uFEFF"))
	if len([]rune(cleaned)) < 15 {
		return ""
	}
	return cleaned
}

func FetchNeteaseLyric(songID string) string {
	return cleanLrc(FetchNeteaseLyricRaw(songID))
}

func FetchQQLyric(songMid string) string {
	endpoint := "https://c.y.qq.com/lyric/fcgi-bin/fcg_query_lyric_new.fcg?songmid=" + url.QueryEscape(songMid) + "&format=json&nobase64=1"
	var data struct {
		Lyric string `json:"lyric"`
	}
	if err := FetchJSON(endpoint, http.MethodGet, map[string]string{
		"Referer": "https://y.qq.com/",
	}, "", 4500, &data); err != nil {
		return ""
	}
	return cleanLrc(data.Lyric)
}

type kugouLyricCand struct {
	ID        string  `json:"id"`
	AccessKey string  `json:"accesskey"`
	Song      string  `json:"song"`
	Duration  int64   `json:"duration"`
	Score     float64 `json:"score"`
}

func searchKugouLyricCandidates(title, artist string, durationSec *int) []kugouLyricCand {
	keyword := title
	if artist != "" {
		keyword = artist + " - " + title
	}
	if strings.TrimSpace(keyword) == "" {
		return nil
	}
	durMs := ""
	if durationSec != nil {
		durMs = strconv.FormatInt(int64(*durationSec)*1000, 10)
	}
	endpoint := "http://krcs.kugou.com/search?ver=1&man=yes&client=mobi&keyword=" + url.QueryEscape(keyword) + "&duration=" + durMs
	var data struct {
		Candidates []kugouLyricCand `json:"candidates"`
	}
	if err := FetchJSON(endpoint, http.MethodGet, nil, "", 4500, &data); err != nil {
		return nil
	}
	return data.Candidates
}

func FetchKugouLyricByQuery(title, artist string, durationSec *int) string {
	candidates := searchKugouLyricCandidates(title, artist, durationSec)
	if len(candidates) == 0 {
		simpTitle := chinese.ToSimplifiedStr(title)
		simpArtist := chinese.ToSimplifiedStr(artist)
		if simpTitle != title || simpArtist != artist {
			candidates = searchKugouLyricCandidates(simpTitle, simpArtist, durationSec)
		}
	}
	if len(candidates) == 0 {
		return ""
	}

	type scored struct {
		rank float64
		cand kugouLyricCand
	}
	var list []scored
	for _, c := range candidates {
		if c.ID == "" || c.AccessKey == "" {
			continue
		}
		songSim := 0.6
		if c.Song != "" {
			songSim = TitleSimilarity(title, c.Song)
		}
		if songSim < 0.45 {
			continue
		}
		durPenalty := 0.0
		if durationSec != nil && c.Duration > 0 {
			diff := math.Abs(float64(c.Duration)/1000.0 - float64(*durationSec))
			if diff > 30 {
				durPenalty = 0.35
			} else if diff > 12 {
				durPenalty = 0.1
			}
		}
		rank := songSim - durPenalty + (c.Score/100.0)*0.15
		list = append(list, scored{rank: rank, cand: c})
	}
	if len(list) == 0 {
		return ""
	}
	sort.Slice(list, func(i, j int) bool { return list[i].rank > list[j].rank })
	best := list[0].cand

	dlURL := "http://lyrics.kugou.com/download?ver=1&client=pc&id=" + url.QueryEscape(best.ID) + "&accesskey=" + url.QueryEscape(best.AccessKey) + "&fmt=lrc&charset=utf8"
	var dl struct {
		Content string `json:"content"`
	}
	if err := FetchJSON(dlURL, http.MethodGet, nil, "", 4500, &dl); err != nil || dl.Content == "" {
		return ""
	}
	decoded, err := base64.StdEncoding.DecodeString(dl.Content)
	if err != nil {
		return ""
	}
	return cleanLrc(string(decoded))
}

func FetchLrclibLyric(title, artist string, durationSec *int) string {
	endpoint := "https://lrclib.net/api/search?track_name=" + url.QueryEscape(title)
	if artist != "" {
		endpoint += "&artist_name=" + url.QueryEscape(artist)
	}
	type lrclibItem struct {
		TrackName    string  `json:"trackName"`
		ArtistName   string  `json:"artistName"`
		Duration     float64 `json:"duration"`
		SyncedLyrics string  `json:"syncedLyrics"`
		PlainLyrics  string  `json:"plainLyrics"`
	}
	var data []lrclibItem
	if err := FetchJSON(endpoint, http.MethodGet, map[string]string{
		"User-Agent": "SonicTag/2.0.0",
	}, "", 5000, &data); err != nil {
		return ""
	}

	queryHasMedley := medleySepRe.MatchString(title)
	type scored struct {
		rank float64
		item lrclibItem
	}
	var list []scored
	for _, d := range data {
		hasSynced := strings.TrimSpace(d.SyncedLyrics) != ""
		hasPlain := strings.TrimSpace(d.PlainLyrics) != ""
		if !hasSynced && !hasPlain {
			continue
		}
		tn := strings.TrimSpace(d.TrackName)
		if !queryHasMedley && medleySpacedRe.MatchString(tn) {
			continue
		}
		tSim := 0.0
		if tn != "" {
			tSim = TitleSimilarity(title, tn)
		}
		aSim := 0.6
		if artist != "" && d.ArtistName != "" {
			aSim = TokenSimilarity(artist, d.ArtistName)
		}
		if tSim < 0.55 || (artist != "" && d.ArtistName != "" && aSim < 0.35) {
			continue
		}
		durDiff := 0.0
		if durationSec != nil && d.Duration > 0 {
			durDiff = math.Abs(d.Duration - float64(*durationSec))
			if durDiff > 40 {
				continue
			}
		}
		syncedBonus := 0.0
		if hasSynced {
			syncedBonus = 0.25
		}
		durBonus := 0.0
		if durationSec != nil && d.Duration > 0 {
			durBonus = math.Max(0, 0.15-durDiff*0.004)
		}
		list = append(list, scored{rank: tSim + aSim*0.5 + syncedBonus + durBonus, item: d})
	}
	if len(list) == 0 {
		return ""
	}
	sort.Slice(list, func(i, j int) bool { return list[i].rank > list[j].rank })
	best := list[0].item
	raw := best.SyncedLyrics
	if strings.TrimSpace(raw) == "" {
		raw = best.PlainLyrics
	}
	return cleanLrc(raw)
}

type ResolvedLyrics struct {
	Lyrics     string
	SourceName string
}

func fetchNativeCandidateLyrics(c models.ScrapeCandidate) *ResolvedLyrics {
	if cleaned := cleanLrc(models.DerefStr(c.Lyrics)); cleaned != "" {
		return &ResolvedLyrics{Lyrics: cleaned, SourceName: models.GetSourceDisplayName(c.SourceID)}
	}
	if c.SourceID == "qq" && c.SourceTrackID != "" {
		if lrc := FetchQQLyric(c.SourceTrackID); lrc != "" {
			return &ResolvedLyrics{Lyrics: lrc, SourceName: "QQ音乐"}
		}
	} else if c.SourceID == "netease" && c.SourceTrackID != "" {
		if lrc := FetchNeteaseLyric(c.SourceTrackID); lrc != "" {
			return &ResolvedLyrics{Lyrics: lrc, SourceName: "网易云音乐"}
		}
	}
	return nil
}

func ResolveLyricsWithSource(candidate models.ScrapeCandidate, fallbackCandidates []models.ScrapeCandidate) *ResolvedLyrics {
	if primary := fetchNativeCandidateLyrics(candidate); primary != nil {
		return primary
	}
	for _, alt := range fallbackCandidates {
		if alt.ID == candidate.ID || alt.Score < 70 {
			continue
		}
		if TitleSimilarity(candidate.Title, alt.Title) < 0.6 {
			continue
		}
		if res := fetchNativeCandidateLyrics(alt); res != nil {
			return res
		}
	}

	primaryArtist := ""
	if parts := artistSplitRe.Split(candidate.Artist, -1); len(parts) > 0 {
		primaryArtist = strings.TrimSpace(parts[0])
	}

	if candidate.SourceID != "qq" {
		var artPtr *string
		if primaryArtist != "" {
			sa := chinese.ToSimplifiedStr(primaryArtist)
			artPtr = &sa
		}
		var albPtr *string
		if candidate.Album != nil {
			salb := chinese.ToSimplifiedStr(*candidate.Album)
			albPtr = &salb
		}
		q := ScrapeQuery{
			Title:    chinese.ToSimplifiedStr(candidate.Title),
			Artist:   artPtr,
			Album:    albPtr,
			Duration: candidate.Duration,
		}
		if qqCands, err := SearchQQ(q); err == nil {
			for _, c := range qqCands {
				if c.Score < 75 || TitleSimilarity(candidate.Title, c.Title) < 0.65 {
					continue
				}
				if candidate.Duration != nil && c.Duration != nil && math.Abs(float64(*candidate.Duration-*c.Duration)) > 15 {
					continue
				}
				if c.SourceTrackID != "" {
					if lrc := FetchQQLyric(c.SourceTrackID); lrc != "" {
						return &ResolvedLyrics{Lyrics: lrc, SourceName: "QQ音乐"}
					}
				}
				break
			}
		}
	}

	if lrc := FetchKugouLyricByQuery(candidate.Title, primaryArtist, candidate.Duration); lrc != "" {
		return &ResolvedLyrics{Lyrics: lrc, SourceName: "酷狗音乐"}
	}
	if lrc := FetchLrclibLyric(candidate.Title, primaryArtist, candidate.Duration); lrc != "" {
		return &ResolvedLyrics{Lyrics: lrc, SourceName: "LRCLIB"}
	}
	return nil
}
