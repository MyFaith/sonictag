package chinese

import (
	"sync"

	"github.com/longbridgeapp/opencc"
	"github.com/MyFaith/sonictag/packages/server/internal/models"
)

var (
	t2sOnce sync.Once
	t2sConv *opencc.OpenCC
)

func getT2S() *opencc.OpenCC {
	t2sOnce.Do(func() {
		c, err := opencc.New("t2s")
		if err == nil {
			t2sConv = c
		}
	})
	return t2sConv
}

func ToSimplifiedStr(text string) string {
	if text == "" {
		return ""
	}
	c := getT2S()
	if c == nil {
		return text
	}
	out, err := c.Convert(text)
	if err != nil {
		return text
	}
	return out
}

func ToSimplifiedOpt(text *string) *string {
	if text == nil {
		return nil
	}
	if *text == "" {
		empty := ""
		return &empty
	}
	v := ToSimplifiedStr(*text)
	return &v
}

func ConvertCandidateToSimplified(candidate models.ScrapeCandidate) models.ScrapeCandidate {
	out := candidate.Clone()
	out.Title = ToSimplifiedStr(out.Title)
	out.Artist = ToSimplifiedStr(out.Artist)
	out.AlbumArtist = ToSimplifiedOpt(out.AlbumArtist)
	out.Album = ToSimplifiedOpt(out.Album)
	out.Genre = ToSimplifiedOpt(out.Genre)
	out.Lyrics = ToSimplifiedOpt(out.Lyrics)
	return out
}

func ConvertMetadataToSimplified(meta models.TrackMetadata) models.TrackMetadata {
	out := meta.Clone()
	out.Title = ToSimplifiedOpt(out.Title)
	out.Artist = ToSimplifiedOpt(out.Artist)
	out.AlbumArtist = ToSimplifiedOpt(out.AlbumArtist)
	out.Album = ToSimplifiedOpt(out.Album)
	out.Genre = ToSimplifiedOpt(out.Genre)
	out.Lyrics = ToSimplifiedOpt(out.Lyrics)
	return out
}
