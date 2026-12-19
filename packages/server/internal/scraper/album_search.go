package scraper

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/MyFaith/sonictag/packages/server/internal/models"
	"github.com/MyFaith/sonictag/packages/server/internal/pathmeta"
)

type AlbumTrackEntry struct {
	SourceTrackID string
	Title         string
	Artist        string
	Duration      *int
	TrackNumber   int
	DiscNumber    *int
}

type AlbumReleaseResult struct {
	SourceID    string
	AlbumID     string
	AlbumTitle  string
	AlbumArtist string
	Year        *int
	Genre       *string
	CoverURL    *string
	Tracks      []AlbumTrackEntry
}

type AlignedAlbumMatch struct {
	Release    AlbumReleaseResult
	Confidence int
	Matches    map[string]models.ScrapeCandidate
}

func searchNeteaseAlbums(keyword string) []AlbumReleaseResult {
	endpoint := "https://music.163.com/api/cloudsearch/pc?s=" + url.QueryEscape(keyword) + "&type=10&limit=4&offset=0"
	var data struct {
		Result struct {
			Albums []struct {
				ID     int64  `json:"id"`
				Name   string `json:"name"`
				PicURL string `json:"picUrl"`
			} `json:"albums"`
		} `json:"result"`
	}
	if err := FetchJSON(endpoint, http.MethodPost, map[string]string{
		"Referer":      "https://music.163.com/",
		"Content-Type": "application/x-www-form-urlencoded",
	}, "", 7000, &data); err != nil {
		return nil
	}

	var results []AlbumReleaseResult
	limit := len(data.Result.Albums)
	if limit > 3 {
		limit = 3
	}
	for _, alb := range data.Result.Albums[:limit] {
		if alb.ID == 0 {
			continue
		}
		detailURL := fmt.Sprintf("https://music.163.com/api/v1/album/%d", alb.ID)
		var detail struct {
			Album struct {
				Name   string `json:"name"`
				PicURL string `json:"picUrl"`
				Artist struct {
					Name string `json:"name"`
				} `json:"artist"`
				Artists []struct {
					Name string `json:"name"`
				} `json:"artists"`
				PublishTime int64 `json:"publishTime"`
			} `json:"album"`
			Songs []struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
				DT   int64  `json:"dt"`
				No   int    `json:"no"`
				CD   string `json:"cd"`
				Ar   []struct {
					Name string `json:"name"`
				} `json:"ar"`
			} `json:"songs"`
		}
		if err := FetchJSON(detailURL, http.MethodGet, map[string]string{
			"Referer": "https://music.163.com/",
		}, "", 7000, &detail); err != nil || len(detail.Songs) == 0 {
			continue
		}
		albArtist := detail.Album.Artist.Name
		if albArtist == "" && len(detail.Album.Artists) > 0 {
			var names []string
			for _, a := range detail.Album.Artists {
				names = append(names, a.Name)
			}
			albArtist = strings.Join(names, " / ")
		}
		if albArtist == "" {
			albArtist = "Unknown Artist"
		}
		var year *int
		if detail.Album.PublishTime > 0 {
			y := time.UnixMilli(detail.Album.PublishTime).UTC().Year()
			year = &y
		}
		albTitle := detail.Album.Name
		if albTitle == "" {
			albTitle = alb.Name
		}
		cover := detail.Album.PicURL
		if cover == "" {
			cover = alb.PicURL
		}

		tracks := make([]AlbumTrackEntry, 0, len(detail.Songs))
		for idx, s := range detail.Songs {
			var arts []string
			for _, a := range s.Ar {
				arts = append(arts, a.Name)
			}
			sArt := albArtist
			if len(arts) > 0 {
				sArt = strings.Join(arts, " / ")
			}
			var dur *int
			if s.DT > 0 {
				d := int(math.Round(float64(s.DT) / 1000.0))
				dur = &d
			}
			tn := idx + 1
			if s.No > 0 {
				tn = s.No
			}
			disc := 1
			if d, err := strconv.Atoi(s.CD); err == nil && d > 0 {
				disc = d
			}
			tracks = append(tracks, AlbumTrackEntry{
				SourceTrackID: strconv.FormatInt(s.ID, 10),
				Title:         s.Name,
				Artist:        sArt,
				Duration:      dur,
				TrackNumber:   tn,
				DiscNumber:    &disc,
			})
		}
		results = append(results, AlbumReleaseResult{
			SourceID:    "netease",
			AlbumID:     strconv.FormatInt(alb.ID, 10),
			AlbumTitle:  albTitle,
			AlbumArtist: albArtist,
			Year:        year,
			CoverURL:    optStr(cover),
			Tracks:      tracks,
		})
	}
	return results
}

func searchQQAlbums(keyword string) []AlbumReleaseResult {
	payload := map[string]any{
		"comm": map[string]any{"ct": 19, "cv": 1859, "uin": 0},
		"req_0": map[string]any{
			"method": "DoSearchForQQMusicDesktop",
			"module": "music.search.SearchCgiService",
			"param":  map[string]any{"grp": 1, "num_per_page": 4, "page_num": 1, "query": keyword, "search_type": 8},
		},
	}
	b, _ := json.Marshal(payload)
	var data struct {
		Req0 struct {
			Data struct {
				Body struct {
					Album struct {
						List []struct {
							AlbumMID   string `json:"albumMID"`
							AlbumName  string `json:"albumName"`
							SingerName string `json:"singerName"`
							PublicTime string `json:"publicTime"`
						} `json:"list"`
					} `json:"album"`
				} `json:"body"`
			} `json:"data"`
		} `json:"req_0"`
	}
	if err := FetchJSON("https://u.y.qq.com/cgi-bin/musicu.fcg", http.MethodPost, map[string]string{
		"Referer":      "https://y.qq.com/",
		"Content-Type": "application/json",
	}, string(b), 7000, &data); err != nil {
		return nil
	}

	type albMeta struct {
		mid, title, artist, pubTime string
	}
	var albums []albMeta
	for _, a := range data.Req0.Data.Body.Album.List {
		mid := strings.TrimSpace(a.AlbumMID)
		if mid == "" {
			continue
		}
		art := a.SingerName
		if art == "" {
			art = "Unknown Artist"
		}
		albums = append(albums, albMeta{mid, a.AlbumName, art, a.PublicTime})
	}

	if len(albums) == 0 {
		sp := map[string]any{
			"comm": map[string]any{"ct": 19, "cv": 1859, "uin": 0},
			"req_0": map[string]any{
				"method": "DoSearchForQQMusicDesktop",
				"module": "music.search.SearchCgiService",
				"param":  map[string]any{"grp": 1, "num_per_page": 10, "page_num": 1, "query": keyword, "search_type": 0},
			},
		}
		sb, _ := json.Marshal(sp)
		var sdata struct {
			Req0 struct {
				Data struct {
					Body struct {
						Song struct {
							List []struct {
								Singer []struct {
									Name string `json:"name"`
								} `json:"singer"`
								Album struct {
									Mid        string `json:"mid"`
									Name       string `json:"name"`
									TimePublic string `json:"time_public"`
								} `json:"album"`
							} `json:"list"`
						} `json:"song"`
					} `json:"body"`
				} `json:"data"`
			} `json:"req_0"`
		}
		if FetchJSON("https://u.y.qq.com/cgi-bin/musicu.fcg", http.MethodPost, map[string]string{
			"Referer":      "https://y.qq.com/",
			"Content-Type": "application/json",
		}, string(sb), 7000, &sdata) == nil {
			seen := map[string]struct{}{}
			for _, s := range sdata.Req0.Data.Body.Song.List {
				mid := strings.TrimSpace(s.Album.Mid)
				if mid == "" {
					continue
				}
				if _, dup := seen[mid]; dup {
					continue
				}
				seen[mid] = struct{}{}
				var singers []string
				for _, sg := range s.Singer {
					singers = append(singers, sg.Name)
				}
				art := "Unknown Artist"
				if len(singers) > 0 {
					art = strings.Join(singers, " / ")
				}
				albums = append(albums, albMeta{mid, s.Album.Name, art, s.Album.TimePublic})
			}
		}
	}

	limit := len(albums)
	if limit > 4 {
		limit = 4
	}
	var results []AlbumReleaseResult
	for _, am := range albums[:limit] {
		p := map[string]any{
			"comm": map[string]any{"ct": 24, "cv": 10000},
			"req_0": map[string]any{
				"module": "music.musichallAlbum.AlbumSongList",
				"method": "GetAlbumSongList",
				"param":  map[string]any{"albumMid": am.mid, "begin": 0, "num": 60, "order": 2},
			},
		}
		pb, _ := json.Marshal(p)
		var ldata struct {
			Req0 struct {
				Data struct {
					SongList []struct {
						SongInfo struct {
							ID         int64  `json:"id"`
							Mid        string `json:"mid"`
							Title      string `json:"title"`
							Name       string `json:"name"`
							Interval   int    `json:"interval"`
							IndexAlbum int    `json:"index_album"`
							IndexCD    int    `json:"index_cd"`
							Singer     []struct {
								Name string `json:"name"`
							} `json:"singer"`
						} `json:"songInfo"`
					} `json:"songList"`
				} `json:"data"`
			} `json:"req_0"`
		}
		if err := FetchJSON("https://u.y.qq.com/cgi-bin/musicu.fcg", http.MethodPost, map[string]string{
			"Referer":      "https://y.qq.com/",
			"Content-Type": "application/json",
		}, string(pb), 7000, &ldata); err != nil || len(ldata.Req0.Data.SongList) == 0 {
			continue
		}

		tracks := make([]AlbumTrackEntry, 0, len(ldata.Req0.Data.SongList))
		for idx, item := range ldata.Req0.Data.SongList {
			s := item.SongInfo
			var singers []string
			for _, sg := range s.Singer {
				singers = append(singers, sg.Name)
			}
			sArt := am.artist
			if len(singers) > 0 {
				sArt = strings.Join(singers, " / ")
			}
			title := s.Title
			if title == "" {
				title = s.Name
			}
			sid := s.Mid
			if sid == "" && s.ID != 0 {
				sid = strconv.FormatInt(s.ID, 10)
			}
			if sid == "" {
				sid = strconv.Itoa(idx)
			}
			var dur *int
			if s.Interval > 0 {
				d := s.Interval
				dur = &d
			}
			tn := idx + 1
			if s.IndexAlbum > 0 {
				tn = s.IndexAlbum
			}
			disc := 1
			if s.IndexCD > 0 {
				disc = s.IndexCD
			}
			tracks = append(tracks, AlbumTrackEntry{
				SourceTrackID: sid,
				Title:         title,
				Artist:        sArt,
				Duration:      dur,
				TrackNumber:   tn,
				DiscNumber:    &disc,
			})
		}
		cover := "https://y.gtimg.cn/music/photo_new/T002R800x800M000" + am.mid + ".jpg"
		results = append(results, AlbumReleaseResult{
			SourceID:    "qq",
			AlbumID:     am.mid,
			AlbumTitle:  am.title,
			AlbumArtist: am.artist,
			Year:        extractYearPrefix(am.pubTime),
			CoverURL:    &cover,
			Tracks:      tracks,
		})
	}
	return results
}

func searchItunesAlbums(keyword, country string) []AlbumReleaseResult {
	endpoint := "https://itunes.apple.com/search?term=" + url.QueryEscape(keyword) + "&entity=album&country=" + country + "&limit=4"
	var searchData struct {
		Results []struct {
			CollectionID     int64  `json:"collectionId"`
			CollectionName   string `json:"collectionName"`
			ArtistName       string `json:"artistName"`
			ReleaseDate      string `json:"releaseDate"`
			ArtworkURL100    string `json:"artworkUrl100"`
			PrimaryGenreName string `json:"primaryGenreName"`
		} `json:"results"`
	}
	if err := FetchJSON(endpoint, http.MethodGet, nil, "", 7000, &searchData); err != nil {
		return nil
	}

	var results []AlbumReleaseResult
	count := 0
	for _, col := range searchData.Results {
		if col.CollectionID == 0 || count >= 2 {
			continue
		}
		count++
		lookupURL := fmt.Sprintf("https://itunes.apple.com/lookup?id=%d&entity=song&country=%s", col.CollectionID, country)
		var lookupData struct {
			Results []struct {
				WrapperType     string `json:"wrapperType"`
				Kind            string `json:"kind"`
				TrackID         int64  `json:"trackId"`
				TrackName       string `json:"trackName"`
				ArtistName      string `json:"artistName"`
				TrackTimeMillis int64  `json:"trackTimeMillis"`
				TrackNumber     int    `json:"trackNumber"`
				DiscNumber      int    `json:"discNumber"`
			} `json:"results"`
		}
		if err := FetchJSON(lookupURL, http.MethodGet, nil, "", 7000, &lookupData); err != nil {
			continue
		}

		albArtist := col.ArtistName
		if albArtist == "" {
			albArtist = "Unknown Artist"
		}
		var tracks []AlbumTrackEntry
		for idx, t := range lookupData.Results {
			if t.WrapperType != "track" || t.Kind != "song" {
				continue
			}
			sArt := t.ArtistName
			if sArt == "" {
				sArt = albArtist
			}
			var dur *int
			if t.TrackTimeMillis > 0 {
				d := int(math.Round(float64(t.TrackTimeMillis) / 1000.0))
				dur = &d
			}
			tn := idx + 1
			if t.TrackNumber > 0 {
				tn = t.TrackNumber
			}
			disc := 1
			if t.DiscNumber > 0 {
				disc = t.DiscNumber
			}
			sid := strconv.Itoa(idx)
			if t.TrackID > 0 {
				sid = strconv.FormatInt(t.TrackID, 10)
			}
			tracks = append(tracks, AlbumTrackEntry{
				SourceTrackID: sid,
				Title:         t.TrackName,
				Artist:        sArt,
				Duration:      dur,
				TrackNumber:   tn,
				DiscNumber:    &disc,
			})
		}
		if len(tracks) == 0 {
			continue
		}
		var coverURL *string
		if col.ArtworkURL100 != "" {
			u := strings.ReplaceAll(col.ArtworkURL100, "100x100bb", "800x800bb")
			coverURL = &u
		}
		results = append(results, AlbumReleaseResult{
			SourceID:    "itunes",
			AlbumID:     strconv.FormatInt(col.CollectionID, 10),
			AlbumTitle:  col.CollectionName,
			AlbumArtist: albArtist,
			Year:        extractYearPrefix(col.ReleaseDate),
			Genre:       optStr(col.PrimaryGenreName),
			CoverURL:    coverURL,
			Tracks:      tracks,
		})
	}
	return results
}

func AlignAlbumToLocalTracks(
	localTracks []models.TrackRecord,
	release AlbumReleaseResult,
	expectedAlbum string,
	expectedArtists []string,
) *AlignedAlbumMatch {
	if len(localTracks) == 0 || len(release.Tracks) == 0 {
		return nil
	}
	albumSim := BilingualSimilarity(expectedAlbum, release.AlbumTitle)
	artistSim := 0.5
	if len(expectedArtists) > 0 {
		artistSim = 0
		for _, a := range expectedArtists {
			if s := BilingualSimilarity(a, release.AlbumArtist); s > artistSim {
				artistSim = s
			}
		}
	}
	if albumSim < 0.45 {
		return nil
	}
	if len(expectedArtists) > 0 && artistSim < 0.35 {
		return nil
	}

	ordered := make([]models.TrackRecord, len(localTracks))
	copy(ordered, localTracks)
	sort.SliceStable(ordered, func(i, j int) bool {
		da, db := 1, 1
		if ordered[i].OriginalMeta.DiscNumber != nil {
			da = *ordered[i].OriginalMeta.DiscNumber
		}
		if ordered[j].OriginalMeta.DiscNumber != nil {
			db = *ordered[j].OriginalMeta.DiscNumber
		}
		if da != db {
			return da < db
		}
		ta, tb := 999, 999
		if ordered[i].OriginalMeta.TrackNumber != nil {
			ta = *ordered[i].OriginalMeta.TrackNumber
		}
		if ordered[j].OriginalMeta.TrackNumber != nil {
			tb = *ordered[j].OriginalMeta.TrackNumber
		}
		if ta != tb {
			return ta < tb
		}
		return ordered[i].FileName < ordered[j].FileName
	})

	type pair struct {
		localIdx  int
		remoteIdx int
		score     int
	}
	var pairs []pair
	for i, local := range ordered {
		localTrk := local.OriginalMeta.TrackNumber
		localDisc := 1
		if local.OriginalMeta.DiscNumber != nil {
			localDisc = *local.OriginalMeta.DiscNumber
		}
		localDur := local.OriginalMeta.Duration
		effTitle := strings.TrimSpace(models.DerefStr(local.OriginalMeta.Title))
		if pathmeta.IsPlaceholderTitle(local.OriginalMeta.Title) {
			effTitle = pathmeta.ParseTitleFromFileName(local.FileName).Title
		}
		hasMeaningful := effTitle != "" && !pathmeta.IsPlaceholderTitle(&effTitle)

		for r, remote := range release.Tracks {
			remoteDisc := 1
			if remote.DiscNumber != nil {
				remoteDisc = *remote.DiscNumber
			}
			tSim := 0.0
			if effTitle != "" {
				tSim = TitleSimilarity(effTitle, remote.Title)
			}
			trkMatch := localTrk != nil && *localTrk == remote.TrackNumber && localDisc == remoteDisc

			if hasMeaningful && tSim < 0.25 {
				if localTrk != nil && !trkMatch {
					continue
				}
				if localTrk == nil && r != i {
					continue
				}
			}

			pairScore := 0
			if localTrk != nil && *localTrk == remote.TrackNumber {
				if localDisc == remoteDisc {
					pairScore += 55
				} else {
					pairScore += 35
				}
			} else if localTrk == nil && r == i && len(release.Tracks) == len(ordered) {
				pairScore += 30
			}

			if localDur != nil && remote.Duration != nil {
				diff := math.Abs(float64(*localDur - *remote.Duration))
				if diff <= 3 {
					pairScore += 45
				} else if diff <= 7 {
					pairScore += 32
				} else if diff <= 15 {
					pairScore += 15
				} else if diff > 30 {
					pairScore -= 25
				}
			}

			pairScore += int(math.Round(tSim * 45.0))
			if pairScore >= 55 {
				pairs = append(pairs, pair{i, r, pairScore})
			}
		}
	}

	sort.Slice(pairs, func(i, j int) bool { return pairs[i].score > pairs[j].score })

	matches := map[string]models.ScrapeCandidate{}
	usedLocal := map[int]struct{}{}
	usedRemote := map[int]struct{}{}
	totalScore := 0.0
	aligned := 0

	for _, p := range pairs {
		if _, ok := usedLocal[p.localIdx]; ok {
			continue
		}
		if _, ok := usedRemote[p.remoteIdx]; ok {
			continue
		}
		usedLocal[p.localIdx] = struct{}{}
		usedRemote[p.remoteIdx] = struct{}{}
		local := ordered[p.localIdx]
		remote := release.Tracks[p.remoteIdx]
		aligned++

		candScore := int(math.Round(albumSim*30.0 + artistSim*25.0 + math.Min(45.0, float64(p.score)*0.45)))
		if candScore < 70 {
			candScore = 70
		} else if candScore > 100 {
			candScore = 100
		}
		totalScore += float64(candScore)
		albTitle := release.AlbumTitle
		albArt := release.AlbumArtist
		tn := remote.TrackNumber
		tot := len(release.Tracks)

		matches[local.ID] = models.ScrapeCandidate{
			ID:            fmt.Sprintf("%s:album:%s:%s", release.SourceID, release.AlbumID, remote.SourceTrackID),
			SourceID:      release.SourceID,
			SourceTrackID: remote.SourceTrackID,
			Score:         candScore,
			MatchReason:   "整张专辑音轨对齐",
			Title:         remote.Title,
			Artist:        remote.Artist,
			AlbumArtist:   &albArt,
			Album:         &albTitle,
			Year:          models.CloneIntPtr(release.Year),
			TrackNumber:   &tn,
			TotalTracks:   &tot,
			DiscNumber:    models.CloneIntPtr(remote.DiscNumber),
			Genre:         models.CloneStrPtr(release.Genre),
			CoverURL:      models.CloneStrPtr(release.CoverURL),
			Duration:      models.CloneIntPtr(remote.Duration),
		}
	}

	coverage := float64(aligned) / float64(len(localTracks))
	if aligned < 2 || coverage < 0.55 {
		return nil
	}
	conf := int(math.Round(albumSim*30.0 + artistSim*30.0 + coverage*30.0 + (totalScore/float64(aligned))*0.1))
	return &AlignedAlbumMatch{
		Release:    release,
		Confidence: conf,
		Matches:    matches,
	}
}

func PickBestAlignedAlbum(
	localTracks []models.TrackRecord,
	releases []AlbumReleaseResult,
	expectedAlbum string,
	expectedArtists []string,
	enabledSources []string,
) *AlignedAlbumMatch {
	priority := map[string]int{}
	for i, s := range enabledSources {
		priority[s] = i
	}
	getPrio := func(id string) int {
		if p, ok := priority[id]; ok {
			return p
		}
		return 99
	}

	var candidates []*AlignedAlbumMatch
	for _, rel := range releases {
		if m := AlignAlbumToLocalTracks(localTracks, rel, expectedAlbum, expectedArtists); m != nil {
			candidates = append(candidates, m)
		}
	}
	if len(candidates) == 0 {
		return nil
	}

	isBetter := func(a, b *AlignedAlbumMatch) bool {
		aFull := len(a.Matches) == len(localTracks)
		bFull := len(b.Matches) == len(localTracks)
		if aFull != bFull {
			return aFull
		}
		if aFull && bFull {
			if pa, pb := getPrio(a.Release.SourceID), getPrio(b.Release.SourceID); pa != pb {
				return pa < pb
			}
			return a.Confidence > b.Confidence
		}
		if len(a.Matches) != len(b.Matches) {
			return len(a.Matches) > len(b.Matches)
		}
		diff := a.Confidence - b.Confidence
		if math.Abs(float64(diff)) > 2 {
			return diff > 0
		}
		if pa, pb := getPrio(a.Release.SourceID), getPrio(b.Release.SourceID); pa != pb {
			return pa < pb
		}
		return diff > 0
	}

	best := candidates[0]
	for _, c := range candidates[1:] {
		if isBetter(c, best) {
			best = c
		}
	}
	return best
}

func FindBestAlbumTracklistMatch(
	localTracks []models.TrackRecord,
	expectedAlbum string,
	expectedArtists []string,
	enabledSources []string,
) *AlignedAlbumMatch {
	seen := map[string]struct{}{}
	var keywords []string
	for _, art := range expectedArtists {
		t := strings.TrimSpace(art)
		if t != "" {
			kw := t + " " + strings.TrimSpace(expectedAlbum)
			if _, dup := seen[kw]; !dup {
				seen[kw] = struct{}{}
				keywords = append(keywords, kw)
			}
		}
	}
	if len(keywords) == 0 {
		keywords = append(keywords, strings.TrimSpace(expectedAlbum))
	}
	if len(keywords) > 2 {
		keywords = keywords[:2]
	}

	var allReleases []AlbumReleaseResult
	for _, sourceID := range enabledSources {
		var sourceReleases []AlbumReleaseResult
		for _, kw := range keywords {
			var batch []AlbumReleaseResult
			switch sourceID {
			case "netease":
				batch = searchNeteaseAlbums(kw)
			case "qq":
				batch = searchQQAlbums(kw)
			case "itunes":
				batch = searchItunesAlbums(kw, "hk")
			default:
				continue
			}
			sourceReleases = append(sourceReleases, batch...)
		}
		if len(sourceReleases) == 0 {
			continue
		}
		allReleases = append(allReleases, sourceReleases...)
		if best := PickBestAlignedAlbum(localTracks, sourceReleases, expectedAlbum, expectedArtists, enabledSources); best != nil && len(best.Matches) == len(localTracks) {
			return best
		}
	}
	return PickBestAlignedAlbum(localTracks, allReleases, expectedAlbum, expectedArtists, enabledSources)
}
