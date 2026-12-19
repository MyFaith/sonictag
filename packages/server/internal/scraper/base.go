package scraper

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/MyFaith/sonictag/packages/server/internal/chinese"
)

type ScrapeQuery struct {
	Title           string
	Artist          *string
	ArtistAliases   []string
	Album           *string
	Duration        *int
	SearchWithAlbum bool
}

type ScraperContext struct {
	DiscogsToken string
}

const defaultUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/133.0.0.0 Safari/537.36"

var httpClient = &http.Client{
	Transport: &http.Transport{
		MaxIdleConnsPerHost: 8,
	},
}

func FetchText(rawURL, method string, headers map[string]string, body string, timeoutMs int) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()

	var bodyReader io.Reader
	if body != "" {
		bodyReader = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, bodyReader)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", defaultUA)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d for %s", resp.StatusCode, rawURL)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func FetchJSON(rawURL, method string, headers map[string]string, body string, timeoutMs int, target any) error {
	text, err := FetchText(rawURL, method, headers, body, timeoutMs)
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(text), target)
}

var (
	normPunctRe          = regexp.MustCompile(`[\s\-_.,'"` + "`" + `()\[\]{}【】（）《》·!！?？:：/\\]+`)
	versionTagRe         = regexp.MustCompile(`(?i)\b(?:live|remix|remaster(?:ed)?|acoustic|instrumental|inst|karaoke|kala|off\s*vocal|demo|dj|edit|mix|version|ver|ost|cantonese|mandarin|japanese|english|radio)\b|卡拉\s*ok|伴奏|纯音乐|合唱|现场|重制|粤语|国语|日语|版`)
	instrumentalMarkerRe = regexp.MustCompile(`(?i)\b(?:original\s+)?(?:karaoke|kala|instrumental|inst\.?|off\s*vocal)\b|卡拉\s*ok|伴奏|纯音乐`)
	yearOrFormatRe       = regexp.MustCompile(`(?i)^(?:\d{4}|flac|wav|mp3|ape|dsd|aac|alac|sacd|hi-res|\d+bit)$`)
	parenRe              = regexp.MustCompile(`[\[(【（]([^\]\)】）]+)[\])】）]`)
	multiSpaceRe         = regexp.MustCompile(`\s+`)
	hanRe                = regexp.MustCompile(`[\p{Han}]`)
	latinInstRe          = regexp.MustCompile(`(?i)[\[(【（]?\s*\b(?:original\s+)?(?:karaoke|kala|instrumental|inst\.?|off\s*vocal)\b\s*[\])】）]?`)
)

func NormalizeText(s string) string {
	if s == "" {
		return ""
	}
	simp := strings.ToLower(chinese.ToSimplifiedStr(s))
	return strings.TrimSpace(normPunctRe.ReplaceAllString(simp, " "))
}

func TokenSimilarity(a, b string) float64 {
	na := NormalizeText(a)
	nb := NormalizeText(b)
	if na == "" || nb == "" {
		return 0
	}
	if na == nb {
		return 1.0
	}
	if strings.Contains(na, nb) || strings.Contains(nb, na) {
		la := float64(len([]rune(na)))
		lb := float64(len([]rune(nb)))
		ratio := math.Min(la, lb) / math.Max(la, lb)
		return 0.72 + ratio*0.25
	}

	bigrams := func(s string) map[string]struct{} {
		var chars []rune
		for _, r := range s {
			if !unicode.IsSpace(r) {
				chars = append(chars, r)
			}
		}
		set := map[string]struct{}{}
		if len(chars) < 2 {
			if len(chars) == 1 {
				set[string(chars)] = struct{}{}
			}
			return set
		}
		for i := 0; i+1 < len(chars); i++ {
			set[string(chars[i:i+2])] = struct{}{}
		}
		return set
	}

	sa := bigrams(na)
	sb := bigrams(nb)
	inter := 0
	for k := range sa {
		if _, ok := sb[k]; ok {
			inter++
		}
	}
	union := len(sa) + len(sb) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

func IsInstrumentalTitle(title string) bool {
	return instrumentalMarkerRe.MatchString(title)
}

func splitParentheticalParts(s string) (string, []string) {
	var inners []string
	for _, m := range parenRe.FindAllStringSubmatch(s, -1) {
		if len(m) >= 2 {
			if t := strings.TrimSpace(m[1]); t != "" {
				inners = append(inners, t)
			}
		}
	}
	replaced := parenRe.ReplaceAllString(s, " ")
	main := strings.TrimSpace(multiSpaceRe.ReplaceAllString(replaced, " "))
	return main, inners
}

func BilingualSimilarity(a, b string) float64 {
	direct := TokenSimilarity(a, b)
	if a == "" || b == "" {
		return direct
	}
	mainA, innersA := splitParentheticalParts(a)
	mainB, innersB := splitParentheticalParts(b)

	var partsA, partsB []string
	if mainA != "" {
		partsA = append(partsA, mainA)
	}
	for _, s := range innersA {
		if !yearOrFormatRe.MatchString(s) {
			partsA = append(partsA, s)
		}
	}
	if mainB != "" {
		partsB = append(partsB, mainB)
	}
	for _, s := range innersB {
		if !yearOrFormatRe.MatchString(s) {
			partsB = append(partsB, s)
		}
	}

	best := direct
	for _, sa := range partsA {
		for _, sb := range partsB {
			sim := TokenSimilarity(sa, sb)
			adj := sim * 0.88
			if sim >= 0.99 {
				adj = 0.9
			}
			if adj > best {
				best = adj
			}
		}
	}
	return best
}

func extractVersionTags(s string) map[string]struct{} {
	tags := map[string]struct{}{}
	lower := strings.ToLower(s)
	for _, match := range versionTagRe.FindAllString(lower, -1) {
		clean := strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}
			return r
		}, match)
		switch clean {
		case "ver", "version", "cantonese", "mandarin", "japanese", "english":
		case "karaoke", "kala", "instrumental", "inst", "offvocal", "卡拉ok", "伴奏", "纯音乐":
			tags["instrumental"] = struct{}{}
		case "现场":
			tags["live"] = struct{}{}
		case "remastered", "重制":
			tags["remaster"] = struct{}{}
		default:
			tags[clean] = struct{}{}
		}
	}
	return tags
}

func TitleSimilarity(queryTitle, candidateTitle string) float64 {
	direct := TokenSimilarity(queryTitle, candidateTitle)
	if queryTitle == "" || candidateTitle == "" {
		return direct
	}
	mainA, _ := splitParentheticalParts(queryTitle)
	mainB, _ := splitParentheticalParts(candidateTitle)
	coreA := mainA
	if coreA == "" {
		coreA = queryTitle
	}
	coreB := mainB
	if coreB == "" {
		coreB = candidateTitle
	}
	coreSim := TokenSimilarity(coreA, coreB)
	if coreSim < 0.6 {
		return math.Max(direct, coreSim)
	}

	tagsA := extractVersionTags(queryTitle)
	tagsB := extractVersionTags(candidateTitle)
	factor := 1.0
	if len(tagsA) > 0 && len(tagsB) > 0 {
		shared := 0
		for t := range tagsA {
			if _, ok := tagsB[t]; ok {
				shared++
			}
		}
		if shared == 0 {
			factor = 0.9
		}
	} else if len(tagsA) > 0 || len(tagsB) > 0 {
		factor = 0.92
	}
	return math.Max(direct, coreSim*factor)
}

func ScoreCandidate(query ScrapeQuery, candTitle, candArtist, candAlbum string, candDuration *int) (int, string) {
	titleSim := TitleSimilarity(query.Title, candTitle)

	var artistTerms []string
	if query.Artist != nil && strings.TrimSpace(*query.Artist) != "" {
		artistTerms = append(artistTerms, *query.Artist)
	}
	for _, al := range query.ArtistAliases {
		if strings.TrimSpace(al) != "" {
			artistTerms = append(artistTerms, al)
		}
	}

	artistSim := 0.6
	if len(artistTerms) > 0 {
		artistSim = 0
		if candArtist != "" {
			for _, term := range artistTerms {
				if s := BilingualSimilarity(term, candArtist); s > artistSim {
					artistSim = s
				}
			}
		}
	}

	hasQueryAlbum := query.Album != nil && strings.TrimSpace(*query.Album) != ""
	hasCandAlbum := strings.TrimSpace(candAlbum) != ""
	albumSim := 0.5
	if hasQueryAlbum {
		albumSim = 0
		if hasCandAlbum {
			albumSim = BilingualSimilarity(*query.Album, candAlbum)
		}
	}

	durBonus := 0.0
	if query.Duration != nil && candDuration != nil {
		diff := math.Abs(float64(*query.Duration - *candDuration))
		if diff <= 3 {
			durBonus = 8.0
		} else if diff <= 8 {
			durBonus = 4.0
		} else if diff > 30 {
			durBonus = -12.0
		}
	}

	var rawScore float64
	if hasQueryAlbum {
		rawScore = titleSim*44.0 + artistSim*26.0 + albumSim*22.0 + durBonus
		if !hasCandAlbum {
			rawScore -= 6.0
		} else if albumSim < 0.35 {
			rawScore -= 14.0
		}
	} else {
		rawScore = titleSim*52.0 + artistSim*28.0 + albumSim*14.0 + durBonus
	}

	if strings.TrimSpace(query.Title) != "" && titleSim < 0.25 {
		rawScore -= 35.0
	}
	if len(artistTerms) > 0 && strings.TrimSpace(candArtist) != "" && artistSim < 0.25 {
		rawScore -= 25.0
	}
	if strings.TrimSpace(query.Title) != "" && strings.TrimSpace(candTitle) != "" &&
		IsInstrumentalTitle(query.Title) != IsInstrumentalTitle(candTitle) {
		rawScore -= 22.0
	}

	score := int(math.Round(rawScore))
	if score < 0 {
		score = 0
	} else if score > 100 {
		score = 100
	}

	var reasons []string
	if titleSim >= 0.9 {
		reasons = append(reasons, "标题精确")
	} else if titleSim >= 0.6 {
		reasons = append(reasons, "标题相近")
	}
	if len(artistTerms) > 0 && artistSim >= 0.8 {
		reasons = append(reasons, "歌手匹配")
	}
	if hasQueryAlbum && hasCandAlbum && albumSim >= 0.75 {
		reasons = append(reasons, "专辑一致")
	}
	if durBonus >= 4.0 {
		reasons = append(reasons, "时长吻合")
	}
	reason := "模糊匹配"
	if len(reasons) > 0 {
		reason = strings.Join(reasons, " · ")
	}
	return score, reason
}

func BuildSearchKeyword(query ScrapeQuery) string {
	title := strings.TrimSpace(query.Title)
	if title != "" && hanRe.MatchString(title) && latinInstRe.MatchString(title) {
		stripped := latinInstRe.ReplaceAllString(title, " ")
		collapsed := strings.TrimSpace(multiSpaceRe.ReplaceAllString(stripped, " "))
		title = chinese.ToSimplifiedStr(collapsed) + " 伴奏"
	}

	var parts []string
	if title != "" {
		parts = append(parts, title)
	}
	if query.Artist != nil {
		if a := strings.TrimSpace(*query.Artist); a != "" {
			parts = append(parts, chinese.ToSimplifiedStr(a))
		}
	}
	if query.SearchWithAlbum && query.Album != nil {
		if alb := strings.TrimSpace(*query.Album); alb != "" {
			parts = append(parts, chinese.ToSimplifiedStr(alb))
		}
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}
