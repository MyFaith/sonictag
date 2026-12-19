package scraper

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"

	"github.com/MyFaith/sonictag/packages/server/internal/chinese"
)

var (
	cjkRe = regexp.MustCompile(`[\p{Han}\p{Hiragana}\p{Katakana}\p{Hangul}]`)

	aliasCacheMu sync.Mutex
	aliasCache   = make(map[string][]string)
)

func ContainsCJK(text string) bool {
	return cjkRe.MatchString(text)
}

func ResolveDynamicArtistAliases(artistName *string) []string {
	if artistName == nil {
		return nil
	}
	clean := strings.TrimSpace(*artistName)
	if clean == "" || ContainsCJK(clean) {
		return nil
	}
	cacheKey := NormalizeText(clean)
	if cacheKey == "" {
		return nil
	}

	aliasCacheMu.Lock()
	if hit, ok := aliasCache[cacheKey]; ok {
		aliasCacheMu.Unlock()
		return hit
	}
	aliasCacheMu.Unlock()

	endpoint := "https://musicbrainz.org/ws/2/artist?query=" + url.QueryEscape(clean) + "&fmt=json&limit=3"
	var data struct {
		Artists []struct {
			Name    string `json:"name"`
			Score   int    `json:"score"`
			Aliases []struct {
				Name   string `json:"name"`
				Locale string `json:"locale"`
			} `json:"aliases"`
		} `json:"artists"`
	}

	var found []string
	err := FetchJSON(endpoint, http.MethodGet, map[string]string{
		"User-Agent": "SonicTag/2.0 (https://github.com/MyFaith/sonictag)",
	}, "", 5000, &data)
	if err == nil {
		seen := map[string]struct{}{}
		for _, a := range data.Artists {
			if a.Score < 85 {
				continue
			}
			if hanRe.MatchString(a.Name) {
				simp := chinese.ToSimplifiedStr(a.Name)
				if _, dup := seen[simp]; !dup {
					seen[simp] = struct{}{}
					found = append(found, simp)
				}
			}
			for _, al := range a.Aliases {
				if al.Name == "" {
					continue
				}
				if hanRe.MatchString(al.Name) || strings.HasPrefix(al.Locale, "zh") {
					simp := chinese.ToSimplifiedStr(al.Name)
					if _, dup := seen[simp]; !dup {
						seen[simp] = struct{}{}
						found = append(found, simp)
					}
				}
			}
			break
		}
		if len(found) > 3 {
			found = found[:3]
		}
	}

	aliasCacheMu.Lock()
	aliasCache[cacheKey] = found
	aliasCacheMu.Unlock()
	return found
}
