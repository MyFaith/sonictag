package scraper

import (
	"encoding/json"
	"fmt"
	"html"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/MyFaith/sonictag/packages/server/internal/models"
)

var (
	year4Re     = regexp.MustCompile(`^(\d{4})`)
	dashSplitRe = regexp.MustCompile(`\s+-\s+`)
)

func extractYearPrefix(s string) *int {
	if s == "" {
		return nil
	}
	m := year4Re.FindStringSubmatch(s)
	if len(m) < 2 {
		return nil
	}
	y, err := strconv.Atoi(m[1])
	if err != nil {
		return nil
	}
	return &y
}

func optStr(s string) *string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	v := s
	return &v
}

// ---- 1. NetEase Cloud Music ----

func FetchNeteaseLyricRaw(songID string) string {
	endpoint := "https://music.163.com/api/song/lyric?id=" + url.QueryEscape(songID) + "&lv=1&kv=1&tv=-1"
	var data struct {
		Lrc struct {
			Lyric string `json:"lyric"`
		} `json:"lrc"`
	}
	if err := FetchJSON(endpoint, http.MethodGet, map[string]string{
		"Referer": "https://music.163.com/",
	}, "", 4500, &data); err != nil {
		return ""
	}
	return strings.TrimSpace(data.Lrc.Lyric)
}

func searchNetease(query ScrapeQuery) ([]models.ScrapeCandidate, error) {
	keyword := BuildSearchKeyword(query)
	if keyword == "" {
		return nil, nil
	}
	endpoint := "https://music.163.com/api/cloudsearch/pc?s=" + url.QueryEscape(keyword) + "&type=1&limit=8&offset=0"
	var data struct {
		Result struct {
			Songs []struct {
				ID   int64  `json:"id"`
				Name string `json:"name"`
				DT   int64  `json:"dt"`
				No   int    `json:"no"`
				CD   string `json:"cd"`
				Ar   []struct {
					Name string `json:"name"`
				} `json:"ar"`
				Al struct {
					Name   string `json:"name"`
					PicURL string `json:"picUrl"`
				} `json:"al"`
				PublishTime int64 `json:"publishTime"`
			} `json:"songs"`
		} `json:"result"`
	}
	if err := FetchJSON(endpoint, http.MethodPost, map[string]string{
		"Referer":      "https://music.163.com/",
		"Content-Type": "application/x-www-form-urlencoded",
	}, "", 7000, &data); err != nil {
		return nil, err
	}

	results := make([]models.ScrapeCandidate, 0, len(data.Result.Songs))
	for i, song := range data.Result.Songs {
		var artists []string
		for _, a := range song.Ar {
			artists = append(artists, a.Name)
		}
		artist := "Unknown Artist"
		if len(artists) > 0 {
			artist = strings.Join(artists, " / ")
		}
		albumArtist := artist
		if len(artists) > 0 {
			albumArtist = artists[0]
		}
		var coverURL *string
		if song.Al.PicURL != "" {
			u := song.Al.PicURL + "?param=800y800"
			coverURL = &u
		}
		var dur *int
		if song.DT > 0 {
			d := int(math.Round(float64(song.DT) / 1000.0))
			dur = &d
		}
		var year *int
		if song.PublishTime > 0 {
			y := time.UnixMilli(song.PublishTime).UTC().Year()
			year = &y
		}
		var trk *int
		if song.No > 0 {
			n := song.No
			trk = &n
		}
		disc := 1
		if d, err := strconv.Atoi(song.CD); err == nil && d > 0 {
			disc = d
		}
		score, reason := ScoreCandidate(query, song.Name, artist, song.Al.Name, dur)
		var lrc *string
		if i == 0 {
			lrc = optStr(FetchNeteaseLyricRaw(strconv.FormatInt(song.ID, 10)))
		}
		idStr := strconv.FormatInt(song.ID, 10)
		results = append(results, models.ScrapeCandidate{
			ID:            "netease:" + idStr,
			SourceID:      "netease",
			SourceTrackID: idStr,
			Score:         score,
			MatchReason:   reason,
			Title:         song.Name,
			Artist:        artist,
			AlbumArtist:   &albumArtist,
			Album:         optStr(song.Al.Name),
			Year:          year,
			TrackNumber:   trk,
			DiscNumber:    &disc,
			CoverURL:      coverURL,
			Lyrics:        lrc,
			Duration:      dur,
		})
	}
	sort.SliceStable(results, func(i, j int) bool { return results[i].Score > results[j].Score })
	return results, nil
}

// ---- 2. QQ Music ----

func SearchQQ(query ScrapeQuery) ([]models.ScrapeCandidate, error) {
	keyword := BuildSearchKeyword(query)
	if keyword == "" {
		return nil, nil
	}
	payload := map[string]any{
		"comm": map[string]any{"ct": 19, "cv": 1859, "uin": 0},
		"req_0": map[string]any{
			"method": "DoSearchForQQMusicDesktop",
			"module": "music.search.SearchCgiService",
			"param": map[string]any{
				"grp":          1,
				"num_per_page": 8,
				"page_num":     1,
				"query":        keyword,
				"search_type":  0,
			},
		},
	}
	bodyBytes, _ := json.Marshal(payload)
	var data struct {
		Req0 struct {
			Data struct {
				Body struct {
					Song struct {
						List []struct {
							ID         int64  `json:"id"`
							Mid        string `json:"mid"`
							Title      string `json:"title"`
							Name       string `json:"name"`
							TimePublic string `json:"time_public"`
							Interval   int    `json:"interval"`
							IndexAlbum int    `json:"index_album"`
							IndexCD    int    `json:"index_cd"`
							Singer     []struct {
								Name string `json:"name"`
							} `json:"singer"`
							Album struct {
								Name       string `json:"name"`
								Mid        string `json:"mid"`
								TimePublic string `json:"time_public"`
							} `json:"album"`
						} `json:"list"`
					} `json:"song"`
				} `json:"body"`
			} `json:"data"`
		} `json:"req_0"`
	}
	if err := FetchJSON("https://u.y.qq.com/cgi-bin/musicu.fcg", http.MethodPost, map[string]string{
		"Referer":      "https://y.qq.com/",
		"Content-Type": "application/json",
	}, string(bodyBytes), 7000, &data); err != nil {
		return nil, err
	}

	results := make([]models.ScrapeCandidate, 0, len(data.Req0.Data.Body.Song.List))
	for idx, song := range data.Req0.Data.Body.Song.List {
		title := song.Title
		if title == "" {
			title = song.Name
		}
		if title == "" {
			continue
		}
		var singers []string
		for _, s := range song.Singer {
			singers = append(singers, s.Name)
		}
		artist := "Unknown Artist"
		if len(singers) > 0 {
			artist = strings.Join(singers, " / ")
		}
		albumArtist := artist
		if len(singers) > 0 {
			albumArtist = singers[0]
		}
		pubDate := song.TimePublic
		if pubDate == "" {
			pubDate = song.Album.TimePublic
		}
		var coverURL *string
		if song.Album.Mid != "" {
			u := "https://y.gtimg.cn/music/photo_new/T002R800x800M000" + song.Album.Mid + ".jpg"
			coverURL = &u
		}
		var dur, trk *int
		if song.Interval > 0 {
			d := song.Interval
			dur = &d
		}
		if song.IndexAlbum > 0 {
			n := song.IndexAlbum
			trk = &n
		}
		disc := 1
		if song.IndexCD > 0 {
			disc = song.IndexCD + 1
		}
		score, reason := ScoreCandidate(query, title, artist, song.Album.Name, dur)
		trackID := song.Mid
		if trackID == "" && song.ID != 0 {
			trackID = strconv.FormatInt(song.ID, 10)
		}
		if trackID == "" {
			trackID = fmt.Sprintf("idx-%d", idx)
		}
		results = append(results, models.ScrapeCandidate{
			ID:            "qq:" + trackID,
			SourceID:      "qq",
			SourceTrackID: trackID,
			Score:         score,
			MatchReason:   reason,
			Title:         title,
			Artist:        artist,
			AlbumArtist:   &albumArtist,
			Album:         optStr(song.Album.Name),
			Year:          extractYearPrefix(pubDate),
			TrackNumber:   trk,
			DiscNumber:    &disc,
			CoverURL:      coverURL,
			Duration:      dur,
		})
	}
	sort.SliceStable(results, func(i, j int) bool { return results[i].Score > results[j].Score })
	return results, nil
}

// ---- 3. Kugou ----

func searchKugou(query ScrapeQuery) ([]models.ScrapeCandidate, error) {
	keyword := BuildSearchKeyword(query)
	if keyword == "" {
		return nil, nil
	}
	endpoint := "http://mobilecdn.kugou.com/api/v3/search/song?format=json&keyword=" + url.QueryEscape(keyword) + "&page=1&pagesize=5&showtype=1"
	var data struct {
		Data struct {
			Info []struct {
				Hash       string `json:"hash"`
				SongName   string `json:"songname"`
				SingerName string `json:"singername"`
				AlbumName  string `json:"album_name"`
				Duration   int    `json:"duration"`
				TransParam struct {
					UnionCover string `json:"union_cover"`
				} `json:"trans_param"`
			} `json:"info"`
		} `json:"data"`
	}
	if err := FetchJSON(endpoint, http.MethodGet, nil, "", 7000, &data); err != nil {
		return nil, err
	}

	results := make([]models.ScrapeCandidate, 0, len(data.Data.Info))
	for _, item := range data.Data.Info {
		if item.SongName == "" {
			continue
		}
		artist := item.SingerName
		if artist == "" {
			artist = "Unknown Artist"
		}
		albumArtist := artist
		if parts := strings.FieldsFunc(artist, func(r rune) bool { return r == '、' || r == '/' || r == ',' }); len(parts) > 0 {
			if t := strings.TrimSpace(parts[0]); t != "" {
				albumArtist = t
			}
		}
		var dur *int
		if item.Duration > 0 {
			d := item.Duration
			dur = &d
		}
		var coverURL *string
		if item.TransParam.UnionCover != "" {
			u := strings.ReplaceAll(item.TransParam.UnionCover, "{size}", "400")
			coverURL = &u
		}
		score, reason := ScoreCandidate(query, item.SongName, artist, item.AlbumName, dur)
		id := item.Hash
		if id == "" {
			id = item.SongName + "-" + artist
		}
		results = append(results, models.ScrapeCandidate{
			ID:            "kugou:" + id,
			SourceID:      "kugou",
			SourceTrackID: id,
			Score:         score,
			MatchReason:   reason,
			Title:         item.SongName,
			Artist:        artist,
			AlbumArtist:   &albumArtist,
			Album:         optStr(item.AlbumName),
			CoverURL:      coverURL,
			Duration:      dur,
		})
	}
	sort.SliceStable(results, func(i, j int) bool { return results[i].Score > results[j].Score })
	return results, nil
}

// ---- 4. Kuwo ----

func searchKuwo(query ScrapeQuery) ([]models.ScrapeCandidate, error) {
	keyword := BuildSearchKeyword(query)
	if keyword == "" {
		return nil, nil
	}
	endpoint := "http://search.kuwo.cn/r.s?all=" + url.QueryEscape(keyword) + "&ft=music&itemset=web_2013&client=kt&pn=0&rn=5&rformat=json&encoding=utf8"
	rawText, err := FetchText(endpoint, http.MethodGet, map[string]string{
		"Referer": "http://www.kuwo.cn/",
	}, "", 7000)
	if err != nil {
		return nil, err
	}
	normalized := strings.ReplaceAll(rawText, "'", `"`)
	var parsed struct {
		AbsList []struct {
			SongName        string `json:"SONGNAME"`
			Name            string `json:"NAME"`
			Artist          string `json:"ARTIST"`
			Album           string `json:"ALBUM"`
			Duration        string `json:"DURATION"`
			WebAlbumPicShort string `json:"web_albumpic_short"`
			MusicRID        string `json:"MUSICRID"`
		} `json:"abslist"`
	}
	if err := json.Unmarshal([]byte(normalized), &parsed); err != nil {
		return nil, nil
	}

	results := make([]models.ScrapeCandidate, 0, len(parsed.AbsList))
	for _, item := range parsed.AbsList {
		title := item.SongName
		if title == "" {
			title = item.Name
		}
		if title == "" {
			continue
		}
		title = strings.TrimSpace(strings.ReplaceAll(html.UnescapeString(title), "\u00a0", " "))
		artist := item.Artist
		if artist == "" {
			artist = "Unknown Artist"
		}
		artist = html.UnescapeString(artist)
		artist = strings.ReplaceAll(artist, "\u00a0", " ")
		artist = strings.TrimSpace(strings.ReplaceAll(artist, "&", " / "))
		album := strings.TrimSpace(strings.ReplaceAll(html.UnescapeString(item.Album), "\u00a0", " "))
		var dur *int
		if d, err := strconv.Atoi(item.Duration); err == nil && d > 0 {
			dur = &d
		}
		var coverURL *string
		if item.WebAlbumPicShort != "" {
			p := item.WebAlbumPicShort
			if strings.HasPrefix(p, "120/") {
				p = "500/" + strings.TrimPrefix(p, "120/")
			}
			u := "https://img4.kuwo.cn/star/albumcover/" + p
			coverURL = &u
		}
		score, reason := ScoreCandidate(query, title, artist, album, dur)
		rid := strings.TrimPrefix(item.MusicRID, "MUSIC_")
		if rid == "" {
			rid = title + "-" + artist
		}
		albumArtist := artist
		if parts := strings.Split(artist, " / "); len(parts) > 0 && parts[0] != "" {
			albumArtist = parts[0]
		}
		results = append(results, models.ScrapeCandidate{
			ID:            "kuwo:" + rid,
			SourceID:      "kuwo",
			SourceTrackID: rid,
			Score:         score,
			MatchReason:   reason,
			Title:         title,
			Artist:        artist,
			AlbumArtist:   &albumArtist,
			Album:         optStr(album),
			CoverURL:      coverURL,
			Duration:      dur,
		})
	}
	sort.SliceStable(results, func(i, j int) bool { return results[i].Score > results[j].Score })
	return results, nil
}

// ---- 5. Migu ----

func searchMigu(query ScrapeQuery) ([]models.ScrapeCandidate, error) {
	keyword := BuildSearchKeyword(query)
	if keyword == "" {
		return nil, nil
	}
	endpoint := "https://pd.musicapp.migu.cn/MIGUM3.0/v1.0/content/search_all.do?text=" + url.QueryEscape(keyword) + "&pageNo=1&pageSize=5&searchSwitch=%7B%22song%22%3A1%7D"
	var data struct {
		SongResultData struct {
			Result []struct {
				ID          string `json:"id"`
				CopyrightID string `json:"copyrightId"`
				Name        string `json:"name"`
				Singers     []struct {
					Name string `json:"name"`
				} `json:"singers"`
				Albums []struct {
					Name string `json:"name"`
				} `json:"albums"`
				ImgItems []struct {
					Img string `json:"img"`
				} `json:"imgItems"`
			} `json:"result"`
		} `json:"songResultData"`
	}
	if err := FetchJSON(endpoint, http.MethodGet, map[string]string{
		"Referer": "https://music.migu.cn/",
		"channel": "0146951",
	}, "", 7000, &data); err != nil {
		return nil, err
	}

	results := make([]models.ScrapeCandidate, 0, len(data.SongResultData.Result))
	for _, item := range data.SongResultData.Result {
		if item.Name == "" {
			continue
		}
		var singers []string
		for _, s := range item.Singers {
			singers = append(singers, s.Name)
		}
		artist := "Unknown Artist"
		if len(singers) > 0 {
			artist = strings.Join(singers, " / ")
		}
		albumArtist := artist
		if len(singers) > 0 {
			albumArtist = singers[0]
		}
		album := ""
		if len(item.Albums) > 0 {
			album = item.Albums[0].Name
		}
		var coverURL *string
		if len(item.ImgItems) > 0 {
			if img := item.ImgItems[len(item.ImgItems)-1].Img; img != "" {
				coverURL = &img
			}
		}
		score, reason := ScoreCandidate(query, item.Name, artist, album, nil)
		id := item.CopyrightID
		if id == "" {
			id = item.ID
		}
		if id == "" {
			id = item.Name + "-" + artist
		}
		results = append(results, models.ScrapeCandidate{
			ID:            "migu:" + id,
			SourceID:      "migu",
			SourceTrackID: id,
			Score:         score,
			MatchReason:   reason,
			Title:         item.Name,
			Artist:        artist,
			AlbumArtist:   &albumArtist,
			Album:         optStr(album),
			CoverURL:      coverURL,
		})
	}
	sort.SliceStable(results, func(i, j int) bool { return results[i].Score > results[j].Score })
	return results, nil
}

// ---- 6. iTunes / Apple Music ----

func searchItunes(query ScrapeQuery) ([]models.ScrapeCandidate, error) {
	keyword := BuildSearchKeyword(query)
	if keyword == "" {
		return nil, nil
	}
	endpoint := "https://itunes.apple.com/search?term=" + url.QueryEscape(keyword) + "&media=music&entity=song&limit=5"
	var data struct {
		Results []struct {
			TrackID          int64  `json:"trackId"`
			TrackName        string `json:"trackName"`
			ArtistName       string `json:"artistName"`
			CollectionName   string `json:"collectionName"`
			ReleaseDate      string `json:"releaseDate"`
			TrackTimeMillis  int64  `json:"trackTimeMillis"`
			ArtworkURL100    string `json:"artworkUrl100"`
			TrackNumber      int    `json:"trackNumber"`
			TrackCount       int    `json:"trackCount"`
			DiscNumber       int    `json:"discNumber"`
			PrimaryGenreName string `json:"primaryGenreName"`
		} `json:"results"`
	}
	if err := FetchJSON(endpoint, http.MethodGet, nil, "", 7000, &data); err != nil {
		return nil, err
	}

	results := make([]models.ScrapeCandidate, 0, len(data.Results))
	for _, item := range data.Results {
		if item.TrackName == "" {
			continue
		}
		artist := item.ArtistName
		if artist == "" {
			artist = "Unknown Artist"
		}
		var dur, trk, tot *int
		if item.TrackTimeMillis > 0 {
			d := int(math.Round(float64(item.TrackTimeMillis) / 1000.0))
			dur = &d
		}
		if item.TrackNumber > 0 {
			n := item.TrackNumber
			trk = &n
		}
		if item.TrackCount > 0 {
			c := item.TrackCount
			tot = &c
		}
		disc := 1
		if item.DiscNumber > 0 {
			disc = item.DiscNumber
		}
		var coverURL *string
		if item.ArtworkURL100 != "" {
			u := strings.ReplaceAll(item.ArtworkURL100, "100x100bb", "800x800bb")
			coverURL = &u
		}
		score, reason := ScoreCandidate(query, item.TrackName, artist, item.CollectionName, dur)
		id := item.TrackName + "-" + artist
		if item.TrackID > 0 {
			id = strconv.FormatInt(item.TrackID, 10)
		}
		results = append(results, models.ScrapeCandidate{
			ID:            "itunes:" + id,
			SourceID:      "itunes",
			SourceTrackID: id,
			Score:         score,
			MatchReason:   reason,
			Title:         item.TrackName,
			Artist:        artist,
			AlbumArtist:   &artist,
			Album:         optStr(item.CollectionName),
			Year:          extractYearPrefix(item.ReleaseDate),
			TrackNumber:   trk,
			TotalTracks:   tot,
			DiscNumber:    &disc,
			Genre:         optStr(item.PrimaryGenreName),
			CoverURL:      coverURL,
			Duration:      dur,
		})
	}
	sort.SliceStable(results, func(i, j int) bool { return results[i].Score > results[j].Score })
	return results, nil
}

// ---- 7. MusicBrainz ----

func searchMusicBrainz(query ScrapeQuery) ([]models.ScrapeCandidate, error) {
	var parts []string
	if strings.TrimSpace(query.Title) != "" {
		parts = append(parts, `recording:"`+strings.ReplaceAll(query.Title, `"`, "")+`"`)
	}
	if query.Artist != nil && strings.TrimSpace(*query.Artist) != "" {
		parts = append(parts, `artist:"`+strings.ReplaceAll(*query.Artist, `"`, "")+`"`)
	}
	if query.Album != nil && strings.TrimSpace(*query.Album) != "" {
		parts = append(parts, `release:"`+strings.ReplaceAll(*query.Album, `"`, "")+`"`)
	}
	if len(parts) == 0 {
		return nil, nil
	}
	endpoint := "https://musicbrainz.org/ws/2/recording/?query=" + url.QueryEscape(strings.Join(parts, " AND ")) + "&fmt=json&limit=5"
	var data struct {
		Recordings []struct {
			ID           string `json:"id"`
			Title        string `json:"title"`
			Length       int64  `json:"length"`
			ArtistCredit []struct {
				Name   string `json:"name"`
				Artist struct {
					Name string `json:"name"`
				} `json:"artist"`
			} `json:"artist-credit"`
			Releases []struct {
				ID         string `json:"id"`
				Title      string `json:"title"`
				Date       string `json:"date"`
				TrackCount int    `json:"track-count"`
				Media      []struct {
					Position int `json:"position"`
					Track    []struct {
						Number string `json:"number"`
					} `json:"track"`
				} `json:"media"`
			} `json:"releases"`
			Tags []struct {
				Name  string `json:"name"`
				Count int64  `json:"count"`
			} `json:"tags"`
		} `json:"recordings"`
	}
	if err := FetchJSON(endpoint, http.MethodGet, map[string]string{
		"User-Agent": "SonicTag/2.0.0 (https://github.com/MyFaith/sonictag)",
	}, "", 7000, &data); err != nil {
		return nil, err
	}

	results := make([]models.ScrapeCandidate, 0, len(data.Recordings))
	for _, rec := range data.Recordings {
		if rec.ID == "" || rec.Title == "" {
			continue
		}
		var artists []string
		for _, ac := range rec.ArtistCredit {
			n := ac.Name
			if n == "" {
				n = ac.Artist.Name
			}
			if n != "" {
				artists = append(artists, n)
			}
		}
		artist := "Unknown Artist"
		if len(artists) > 0 {
			artist = strings.Join(artists, " / ")
		}
		albumArtist := artist
		if len(artists) > 0 {
			albumArtist = artists[0]
		}
		var album, coverURL *string
		var year, trk, tot *int
		disc := 1
		if len(rec.Releases) > 0 {
			rel := rec.Releases[0]
			album = optStr(rel.Title)
			year = extractYearPrefix(rel.Date)
			if rel.TrackCount > 0 {
				c := rel.TrackCount
				tot = &c
			}
			if rel.ID != "" {
				u := "https://coverartarchive.org/release/" + rel.ID + "/front-500"
				coverURL = &u
			}
			if len(rel.Media) > 0 {
				if rel.Media[0].Position > 0 {
					disc = rel.Media[0].Position
				}
				if len(rel.Media[0].Track) > 0 {
					if n, err := strconv.Atoi(rel.Media[0].Track[0].Number); err == nil && n > 0 {
						trk = &n
					}
				}
			}
		}
		var dur *int
		if rec.Length > 0 {
			d := int(math.Round(float64(rec.Length) / 1000.0))
			dur = &d
		}
		var genre *string
		if len(rec.Tags) > 0 {
			best := rec.Tags[0]
			for _, t := range rec.Tags[1:] {
				if t.Count > best.Count {
					best = t
				}
			}
			genre = optStr(best.Name)
		}
		score, reason := ScoreCandidate(query, rec.Title, artist, models.DerefStr(album), dur)
		results = append(results, models.ScrapeCandidate{
			ID:            "musicbrainz:" + rec.ID,
			SourceID:      "musicbrainz",
			SourceTrackID: rec.ID,
			Score:         score,
			MatchReason:   reason,
			Title:         rec.Title,
			Artist:        artist,
			AlbumArtist:   &albumArtist,
			Album:         album,
			Year:          year,
			TrackNumber:   trk,
			TotalTracks:   tot,
			DiscNumber:    &disc,
			Genre:         genre,
			CoverURL:      coverURL,
			Duration:      dur,
		})
	}
	sort.SliceStable(results, func(i, j int) bool { return results[i].Score > results[j].Score })
	return results, nil
}

// ---- 8. Deezer ----

func searchDeezer(query ScrapeQuery) ([]models.ScrapeCandidate, error) {
	keyword := BuildSearchKeyword(query)
	if keyword == "" {
		return nil, nil
	}
	endpoint := "https://api.deezer.com/search?q=" + url.QueryEscape(keyword) + "&limit=5"
	var data struct {
		Data []struct {
			ID            int64  `json:"id"`
			Title         string `json:"title"`
			Duration      int    `json:"duration"`
			TrackPosition int    `json:"track_position"`
			DiskNumber    int    `json:"disk_number"`
			Artist        struct {
				Name string `json:"name"`
			} `json:"artist"`
			Album struct {
				Title    string `json:"title"`
				CoverXL  string `json:"cover_xl"`
				CoverBig string `json:"cover_big"`
			} `json:"album"`
		} `json:"data"`
	}
	if err := FetchJSON(endpoint, http.MethodGet, nil, "", 7000, &data); err != nil {
		return nil, err
	}

	results := make([]models.ScrapeCandidate, 0, len(data.Data))
	for _, item := range data.Data {
		if item.Title == "" {
			continue
		}
		artist := item.Artist.Name
		if artist == "" {
			artist = "Unknown Artist"
		}
		var dur, trk *int
		if item.Duration > 0 {
			d := item.Duration
			dur = &d
		}
		if item.TrackPosition > 0 {
			n := item.TrackPosition
			trk = &n
		}
		disc := 1
		if item.DiskNumber > 0 {
			disc = item.DiskNumber
		}
		cover := item.Album.CoverXL
		if cover == "" {
			cover = item.Album.CoverBig
		}
		score, reason := ScoreCandidate(query, item.Title, artist, item.Album.Title, dur)
		idStr := strconv.FormatInt(item.ID, 10)
		results = append(results, models.ScrapeCandidate{
			ID:            "deezer:" + idStr,
			SourceID:      "deezer",
			SourceTrackID: idStr,
			Score:         score,
			MatchReason:   reason,
			Title:         item.Title,
			Artist:        artist,
			AlbumArtist:   &artist,
			Album:         optStr(item.Album.Title),
			TrackNumber:   trk,
			DiscNumber:    &disc,
			CoverURL:      optStr(cover),
			Duration:      dur,
		})
	}
	sort.SliceStable(results, func(i, j int) bool { return results[i].Score > results[j].Score })
	return results, nil
}

// ---- 9. Discogs ----

func searchDiscogs(query ScrapeQuery, ctx ScraperContext) ([]models.ScrapeCandidate, error) {
	keyword := BuildSearchKeyword(query)
	if keyword == "" {
		return nil, nil
	}
	endpoint := "https://api.discogs.com/database/search?q=" + url.QueryEscape(keyword) + "&type=release&per_page=5"
	headers := map[string]string{
		"User-Agent": "SonicTag/2.0.0",
	}
	if tok := strings.TrimSpace(ctx.DiscogsToken); tok != "" {
		headers["Authorization"] = "Discogs token=" + tok
	}
	var data struct {
		Results []struct {
			ID         int64    `json:"id"`
			Title      string   `json:"title"`
			Year       any      `json:"year"`
			Genre      []string `json:"genre"`
			CoverImage string   `json:"cover_image"`
		} `json:"results"`
	}
	if err := FetchJSON(endpoint, http.MethodGet, headers, "", 7000, &data); err != nil {
		return nil, err
	}

	results := make([]models.ScrapeCandidate, 0, len(data.Results))
	for _, item := range data.Results {
		parts := dashSplitRe.Split(item.Title, -1)
		artist := models.DerefStr(query.Artist)
		if artist == "" {
			artist = "Unknown Artist"
		}
		album := item.Title
		if len(parts) >= 2 {
			artist = strings.TrimSpace(parts[0])
			album = strings.TrimSpace(strings.Join(parts[1:], " - "))
		}
		title := query.Title
		if strings.TrimSpace(title) == "" {
			title = album
		}
		var year *int
		switch yv := item.Year.(type) {
		case float64:
			if int(yv) > 0 {
				y := int(yv)
				year = &y
			}
		case string:
			if y, err := strconv.Atoi(yv); err == nil && y > 0 {
				year = &y
			}
		}
		var genre *string
		if len(item.Genre) > 0 {
			genre = optStr(item.Genre[0])
		}
		var coverURL *string
		if item.CoverImage != "" && !strings.HasSuffix(item.CoverImage, "spacer.gif") {
			c := item.CoverImage
			coverURL = &c
		}
		score, reason := ScoreCandidate(query, title, artist, album, nil)
		idStr := strconv.FormatInt(item.ID, 10)
		results = append(results, models.ScrapeCandidate{
			ID:            "discogs:" + idStr,
			SourceID:      "discogs",
			SourceTrackID: idStr,
			Score:         score,
			MatchReason:   reason,
			Title:         title,
			Artist:        artist,
			AlbumArtist:   &artist,
			Album:         &album,
			Year:          year,
			Genre:         genre,
			CoverURL:      coverURL,
		})
	}
	sort.SliceStable(results, func(i, j int) bool { return results[i].Score > results[j].Score })
	return results, nil
}

func IsValidProvider(sourceID string) bool {
	switch sourceID {
	case "netease", "qq", "kugou", "kuwo", "migu", "itunes", "musicbrainz", "deezer", "discogs":
		return true
	default:
		return false
	}
}

func SearchProvider(sourceID string, query ScrapeQuery, ctx ScraperContext) ([]models.ScrapeCandidate, error) {
	switch sourceID {
	case "netease":
		return searchNetease(query)
	case "qq":
		return SearchQQ(query)
	case "kugou":
		return searchKugou(query)
	case "kuwo":
		return searchKuwo(query)
	case "migu":
		return searchMigu(query)
	case "itunes":
		return searchItunes(query)
	case "musicbrainz":
		return searchMusicBrainz(query)
	case "deezer":
		return searchDeezer(query)
	case "discogs":
		return searchDiscogs(query, ctx)
	default:
		return nil, nil
	}
}
