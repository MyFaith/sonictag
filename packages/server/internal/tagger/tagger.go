package tagger

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MyFaith/sonictag/packages/server/internal/envcheck"
	"github.com/MyFaith/sonictag/packages/server/internal/models"
	"github.com/MyFaith/sonictag/packages/server/internal/pathmeta"
	"github.com/bogem/id3v2/v2"
	"github.com/dhowden/tag"
	"github.com/go-flac/flacpicture"
	"github.com/go-flac/flacvorbis"
	"github.com/go-flac/go-flac"
)

var (
	coverCacheMu sync.Mutex
	coverCache   = make(map[string][]byte)
	coverOrder   []string
	coverClient  = &http.Client{Timeout: 8 * time.Second}

	discDirRe      = regexp.MustCompile(`(?i)^(?:cd|disc|disk)\s*\d+$`)
	ffmpegDurRe    = regexp.MustCompile(`Duration:\s*(\d+):(\d+):(\d+(?:\.\d+)?)`)
	ffmpegBitRe    = regexp.MustCompile(`bitrate:\s*(\d+)\s*kb/s`)
	ffmpegSampleRe = regexp.MustCompile(`(\d{4,6})\s*Hz`)
)

func DownloadCoverBuffer(rawURL *string) []byte {
	if rawURL == nil {
		return nil
	}
	u := strings.TrimSpace(*rawURL)
	if u == "" {
		return nil
	}

	coverCacheMu.Lock()
	if cached, ok := coverCache[u]; ok {
		coverCacheMu.Unlock()
		return cached
	}
	coverCacheMu.Unlock()

	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "SonicTag/2.0.0")
	resp, err := coverClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 15<<20))
	if err != nil || len(data) < 256 {
		return nil
	}

	coverCacheMu.Lock()
	if len(coverCache) >= 60 && len(coverOrder) > 0 {
		oldest := coverOrder[0]
		coverOrder = coverOrder[1:]
		delete(coverCache, oldest)
	}
	coverCache[u] = data
	coverOrder = append(coverOrder, u)
	coverCacheMu.Unlock()
	return data
}

func detectImageMime(buf []byte) string {
	if len(buf) >= 8 && bytes.Equal(buf[:8], []byte("\x89PNG\r\n\x1a\n")) {
		return "image/png"
	}
	return "image/jpeg"
}

// ReadAudioHeaderMeta reads embedded tags and audio properties in pure Go,
// with a lightweight ffmpeg -i stderr fallback for uncommon containers.
func ReadAudioHeaderMeta(filePath, ext string) models.TrackMetadata {
	formatStr := strings.ToUpper(strings.TrimPrefix(ext, "."))
	meta := models.TrackMetadata{Format: &formatStr}

	lowerExt := strings.ToLower(ext)
	if lowerExt == ".flac" {
		readFlacStreamInfoAndTags(filePath, &meta)
	} else if lowerExt == ".wav" {
		readWavHeader(filePath, &meta)
	}

	if f, err := os.Open(filePath); err == nil {
		if m, err := tag.ReadFrom(f); err == nil {
			if meta.Title == nil {
				t := strings.TrimSpace(m.Title())
				if !pathmeta.IsPlaceholderTitle(&t) {
					meta.Title = &t
				}
			}
			if meta.Artist == nil {
				a := strings.TrimSpace(m.Artist())
				if !pathmeta.IsPlaceholderArtist(&a) {
					meta.Artist = &a
				}
			}
			if meta.AlbumArtist == nil {
				aa := strings.TrimSpace(m.AlbumArtist())
				if !pathmeta.IsPlaceholderArtist(&aa) {
					meta.AlbumArtist = &aa
				}
			}
			if meta.Album == nil {
				alb := strings.TrimSpace(m.Album())
				if !pathmeta.IsPlaceholderAlbum(&alb) {
					meta.Album = &alb
				}
			}
			if meta.Year == nil && m.Year() > 0 {
				y := m.Year()
				meta.Year = &y
			}
			if meta.TrackNumber == nil {
				tn, tot := m.Track()
				if tn > 0 {
					meta.TrackNumber = &tn
				}
				if tot > 0 && meta.TotalTracks == nil {
					meta.TotalTracks = &tot
				}
			}
			if meta.DiscNumber == nil {
				dn, tot := m.Disc()
				if dn > 0 {
					meta.DiscNumber = &dn
				}
				if tot > 0 && meta.TotalDiscs == nil {
					meta.TotalDiscs = &tot
				}
			}
			if meta.Genre == nil {
				if g := strings.TrimSpace(m.Genre()); g != "" {
					meta.Genre = &g
				}
			}
			if meta.HasEmbeddedCover == nil {
				hasCover := m.Picture() != nil && len(m.Picture().Data) > 0
				meta.HasEmbeddedCover = &hasCover
			}
			if meta.Lyrics == nil {
				if l := strings.TrimSpace(m.Lyrics()); l != "" {
					meta.Lyrics = &l
				}
			}
		}
		_ = f.Close()
	}

	if lowerExt == ".mp3" && (meta.Duration == nil || meta.SampleRate == nil || meta.Bitrate == nil) {
		readMp3Props(filePath, &meta)
	}

	if meta.Duration == nil || meta.SampleRate == nil {
		probeWithFFmpeg(filePath, &meta)
	}

	return meta
}

func readFlacStreamInfoAndTags(filePath string, meta *models.TrackMetadata) {
	f, err := flac.ParseFile(filePath)
	if err != nil {
		return
	}
	info, err := os.Stat(filePath)
	fileSize := int64(0)
	if err == nil {
		fileSize = info.Size()
	}
	for _, block := range f.Meta {
		switch block.Type {
		case flac.StreamInfo:
			if len(block.Data) >= 18 {
				// Bytes 10..18: sampleRate (20 bits), channels (3 bits), bps (5 bits), totalSamples (36 bits)
				sr := (uint32(block.Data[10]) << 12) | (uint32(block.Data[11]) << 4) | (uint32(block.Data[12]) >> 4)
				totalSamples := (uint64(block.Data[13]&0x0F) << 32) |
					(uint64(block.Data[14]) << 24) |
					(uint64(block.Data[15]) << 16) |
					(uint64(block.Data[16]) << 8) |
					uint64(block.Data[17])
				if sr > 0 {
					srInt := int(sr)
					meta.SampleRate = &srInt
					if totalSamples > 0 {
						secs := float64(totalSamples) / float64(sr)
						if secs > 0 {
							dur := int(math.Round(secs))
							if dur > 0 {
								meta.Duration = &dur
							}
							if fileSize > 0 {
								br := int(math.Round((float64(fileSize) * 8) / secs / 1000))
								if br > 0 {
									meta.Bitrate = &br
								}
							}
						}
					}
				}
			}
		case flac.VorbisComment:
			if cmt, err := flacvorbis.ParseFromMetaDataBlock(*block); err == nil {
				if meta.Lyrics == nil {
					if vals, err := cmt.Get("LYRICS"); err == nil && len(vals) > 0 {
						if l := strings.TrimSpace(vals[0]); l != "" {
							meta.Lyrics = &l
						}
					}
				}
				if meta.AlbumArtist == nil {
					if vals, err := cmt.Get("ALBUMARTIST"); err == nil && len(vals) > 0 {
						aa := strings.TrimSpace(vals[0])
						if !pathmeta.IsPlaceholderArtist(&aa) {
							meta.AlbumArtist = &aa
						}
					}
				}
			}
		case flac.Picture:
			has := true
			meta.HasEmbeddedCover = &has
		}
	}
}

func readWavHeader(filePath string, meta *models.TrackMetadata) {
	f, err := os.Open(filePath)
	if err != nil {
		return
	}
	defer f.Close()

	var header [12]byte
	if _, err := io.ReadFull(f, header[:]); err != nil {
		return
	}
	if string(header[:4]) != "RIFF" || string(header[8:12]) != "WAVE" {
		return
	}

	var byteRate, sampleRate uint32
	var dataSize uint32
	for {
		var chunkHdr [8]byte
		if _, err := io.ReadFull(f, chunkHdr[:]); err != nil {
			break
		}
		id := string(chunkHdr[:4])
		size := binary.LittleEndian.Uint32(chunkHdr[4:8])
		if id == "fmt " && size >= 16 {
			fmtBuf := make([]byte, size)
			if _, err := io.ReadFull(f, fmtBuf); err != nil {
				break
			}
			sampleRate = binary.LittleEndian.Uint32(fmtBuf[4:8])
			byteRate = binary.LittleEndian.Uint32(fmtBuf[8:12])
		} else if id == "data" {
			dataSize = size
			break
		} else {
			skip := int64(size)
			if skip%2 == 1 {
				skip++
			}
			if _, err := f.Seek(skip, io.SeekCurrent); err != nil {
				break
			}
		}
	}
	if sampleRate > 0 {
		sr := int(sampleRate)
		meta.SampleRate = &sr
	}
	if byteRate > 0 {
		br := int(byteRate * 8 / 1000)
		if br > 0 {
			meta.Bitrate = &br
		}
		if dataSize > 0 {
			secs := float64(dataSize) / float64(byteRate)
			dur := int(math.Round(secs))
			if dur > 0 {
				meta.Duration = &dur
			}
		}
	}
}

var (
	mp3BitratesV1L3 = [16]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}
	mp3BitratesV2L3 = [16]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}
	mp3SampleRates  = [3][3]int{
		{44100, 48000, 32000}, // MPEG1
		{22050, 24000, 16000}, // MPEG2
		{11025, 12000, 8000},  // MPEG2.5
	}
)

func readMp3Props(filePath string, meta *models.TrackMetadata) {
	f, err := os.Open(filePath)
	if err != nil {
		return
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return
	}
	fileSize := stat.Size()

	// Skip ID3v2 header if present
	var id3Hdr [10]byte
	audioStart := int64(0)
	if _, err := io.ReadFull(f, id3Hdr[:]); err == nil && string(id3Hdr[:3]) == "ID3" {
		size := (int64(id3Hdr[6]&0x7F) << 21) |
			(int64(id3Hdr[7]&0x7F) << 14) |
			(int64(id3Hdr[8]&0x7F) << 7) |
			int64(id3Hdr[9]&0x7F)
		audioStart = 10 + size
		_, _ = f.Seek(audioStart, io.SeekStart)
	} else {
		_, _ = f.Seek(0, io.SeekStart)
	}

	buf := make([]byte, 64*1024)
	n, _ := f.Read(buf)
	buf = buf[:n]

	for i := 0; i+4 <= len(buf); i++ {
		if buf[i] != 0xFF || (buf[i+1]&0xE0) != 0xE0 {
			continue
		}
		verBits := (buf[i+1] >> 3) & 0x03
		layerBits := (buf[i+1] >> 1) & 0x03
		brIdx := (buf[i+2] >> 4) & 0x0F
		srIdx := (buf[i+2] >> 2) & 0x03
		if verBits == 1 || layerBits != 1 || brIdx == 0 || brIdx == 15 || srIdx == 3 {
			continue
		}
		var br, sr, samplesPerFrame int
		switch verBits {
		case 3: // MPEG1
			br = mp3BitratesV1L3[brIdx]
			sr = mp3SampleRates[0][srIdx]
			samplesPerFrame = 1152
		case 2: // MPEG2
			br = mp3BitratesV2L3[brIdx]
			sr = mp3SampleRates[1][srIdx]
			samplesPerFrame = 576
		case 0: // MPEG2.5
			br = mp3BitratesV2L3[brIdx]
			sr = mp3SampleRates[2][srIdx]
			samplesPerFrame = 576
		}
		if sr <= 0 || br <= 0 {
			continue
		}
		if meta.SampleRate == nil {
			s := sr
			meta.SampleRate = &s
		}

		// Check Xing/Info VBR header for exact duration
		audioBytes := fileSize - audioStart - int64(i)
		if audioBytes < 0 {
			audioBytes = fileSize
		}
		frameSlice := buf[i:]
		var xingFrames uint32
		if len(frameSlice) >= 44 {
			for _, off := range []int{21, 36, 13} {
				if off+12 <= len(frameSlice) {
					tagStr := string(frameSlice[off : off+4])
					if tagStr == "Xing" || tagStr == "Info" {
						flags := binary.BigEndian.Uint32(frameSlice[off+4 : off+8])
						if flags&0x1 != 0 {
							xingFrames = binary.BigEndian.Uint32(frameSlice[off+8 : off+12])
						}
						break
					}
				}
			}
		}

		if xingFrames > 0 {
			secs := float64(xingFrames) * float64(samplesPerFrame) / float64(sr)
			dur := int(math.Round(secs))
			if dur > 0 {
				meta.Duration = &dur
				avgBr := int(math.Round(float64(audioBytes) * 8 / secs / 1000))
				if avgBr > 0 {
					meta.Bitrate = &avgBr
				}
			}
		} else {
			meta.Bitrate = &br
			secs := float64(audioBytes) * 8 / float64(br*1000)
			dur := int(math.Round(secs))
			if dur > 0 {
				meta.Duration = &dur
			}
		}
		return
	}
}

func probeWithFFmpeg(filePath string, meta *models.TrackMetadata) {
	bin := envcheck.ResolveFFmpegBin()
	if bin == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, bin, "-hide_banner", "-i", filePath).CombinedOutput()
	text := string(out)
	if meta.Duration == nil {
		if m := ffmpegDurRe.FindStringSubmatch(text); len(m) >= 4 {
			h, _ := strconv.Atoi(m[1])
			mn, _ := strconv.Atoi(m[2])
			s, _ := strconv.ParseFloat(m[3], 64)
			dur := int(math.Round(float64(h*3600+mn*60) + s))
			if dur > 0 {
				meta.Duration = &dur
			}
		}
	}
	if meta.Bitrate == nil {
		if m := ffmpegBitRe.FindStringSubmatch(text); len(m) >= 2 {
			if br, err := strconv.Atoi(m[1]); err == nil && br > 0 {
				meta.Bitrate = &br
			}
		}
	}
	if meta.SampleRate == nil {
		if m := ffmpegSampleRe.FindStringSubmatch(text); len(m) >= 2 {
			if sr, err := strconv.Atoi(m[1]); err == nil && sr > 0 {
				meta.SampleRate = &sr
			}
		}
	}
}

type EmbedTagResult struct {
	Embedded bool
	Note     string
}

func writeTagsMP3(filePath string, meta models.TrackMetadata, coverBuf []byte) error {
	t, err := id3v2.Open(filePath, id3v2.Options{Parse: true})
	if err != nil {
		return err
	}
	defer t.Close()
	t.SetDefaultEncoding(id3v2.EncodingUTF8)

	if meta.Title != nil {
		t.SetTitle(*meta.Title)
	}
	if meta.Artist != nil {
		t.SetArtist(*meta.Artist)
	}
	if meta.AlbumArtist != nil {
		t.DeleteFrames("TPE2")
		t.AddTextFrame("TPE2", id3v2.EncodingUTF8, *meta.AlbumArtist)
	} else if meta.Artist != nil {
		t.DeleteFrames("TPE2")
		t.AddTextFrame("TPE2", id3v2.EncodingUTF8, *meta.Artist)
	}
	if meta.Album != nil {
		t.SetAlbum(*meta.Album)
	}
	if meta.Year != nil && *meta.Year > 0 {
		t.SetYear(strconv.Itoa(*meta.Year))
	}
	if meta.TrackNumber != nil {
		val := strconv.Itoa(*meta.TrackNumber)
		if meta.TotalTracks != nil && *meta.TotalTracks > 0 {
			val = fmt.Sprintf("%d/%d", *meta.TrackNumber, *meta.TotalTracks)
		}
		t.DeleteFrames("TRCK")
		t.AddTextFrame("TRCK", id3v2.EncodingUTF8, val)
	}
	if meta.DiscNumber != nil {
		t.DeleteFrames("TPOS")
		t.AddTextFrame("TPOS", id3v2.EncodingUTF8, strconv.Itoa(*meta.DiscNumber))
	}
	if meta.Genre != nil {
		t.SetGenre(*meta.Genre)
	}
	if meta.Lyrics != nil {
		if trimmed := strings.TrimSpace(*meta.Lyrics); trimmed != "" {
			t.DeleteFrames("USLT")
			t.AddUnsynchronisedLyricsFrame(id3v2.UnsynchronisedLyricsFrame{
				Encoding:          id3v2.EncodingUTF8,
				Language:          "eng",
				ContentDescriptor: "",
				Lyrics:            trimmed,
			})
		}
	}
	if len(coverBuf) > 0 {
		t.DeleteFrames("APIC")
		t.AddAttachedPicture(id3v2.PictureFrame{
			Encoding:    id3v2.EncodingUTF8,
			MimeType:    detectImageMime(coverBuf),
			PictureType: id3v2.PTFrontCover,
			Description: "Cover (front)",
			Picture:     coverBuf,
		})
	}
	return t.Save()
}

func writeTagsFLAC(filePath string, meta models.TrackMetadata, coverBuf []byte) error {
	f, err := flac.ParseFile(filePath)
	if err != nil {
		return err
	}

	var cmt *flacvorbis.MetaDataBlockVorbisComment
	cmtIdx := -1
	for i, blk := range f.Meta {
		if blk.Type == flac.VorbisComment {
			parsed, err := flacvorbis.ParseFromMetaDataBlock(*blk)
			if err == nil {
				cmt = parsed
				cmtIdx = i
				break
			}
		}
	}
	if cmt == nil {
		cmt = flacvorbis.New()
	}

	setField := func(key, val string) {
		keyUpper := strings.ToUpper(key)
		filtered := make([]string, 0, len(cmt.Comments))
		for _, c := range cmt.Comments {
			k, _, ok := strings.Cut(c, "=")
			if ok && strings.ToUpper(strings.TrimSpace(k)) == keyUpper {
				continue
			}
			filtered = append(filtered, c)
		}
		cmt.Comments = filtered
		_ = cmt.Add(keyUpper, val)
	}

	if meta.Title != nil {
		setField("TITLE", *meta.Title)
	}
	if meta.Artist != nil {
		setField("ARTIST", *meta.Artist)
	}
	if meta.AlbumArtist != nil {
		setField("ALBUMARTIST", *meta.AlbumArtist)
	} else if meta.Artist != nil {
		setField("ALBUMARTIST", *meta.Artist)
	}
	if meta.Album != nil {
		setField("ALBUM", *meta.Album)
	}
	if meta.Year != nil && *meta.Year > 0 {
		setField("DATE", strconv.Itoa(*meta.Year))
	}
	if meta.TrackNumber != nil {
		setField("TRACKNUMBER", strconv.Itoa(*meta.TrackNumber))
	}
	if meta.TotalTracks != nil && *meta.TotalTracks > 0 {
		setField("TOTALTRACKS", strconv.Itoa(*meta.TotalTracks))
	}
	if meta.DiscNumber != nil {
		setField("DISCNUMBER", strconv.Itoa(*meta.DiscNumber))
	}
	if meta.Genre != nil {
		setField("GENRE", *meta.Genre)
	}
	if meta.Lyrics != nil {
		if trimmed := strings.TrimSpace(*meta.Lyrics); trimmed != "" {
			setField("LYRICS", trimmed)
		}
	}

	cmtBlock := cmt.Marshal()
	if cmtIdx >= 0 {
		f.Meta[cmtIdx] = &cmtBlock
	} else {
		f.Meta = append(f.Meta, &cmtBlock)
	}

	if len(coverBuf) > 0 {
		mime := detectImageMime(coverBuf)
		pic, err := flacpicture.NewFromImageData(flacpicture.PictureTypeFrontCover, "Cover (front)", coverBuf, mime)
		if err != nil {
			pic = &flacpicture.MetadataBlockPicture{
				PictureType: flacpicture.PictureTypeFrontCover,
				MIME:        mime,
				Description: "Cover (front)",
				ImageData:   coverBuf,
			}
		}
		picBlock := pic.Marshal()
		newMeta := make([]*flac.MetaDataBlock, 0, len(f.Meta)+1)
		for _, blk := range f.Meta {
			if blk.Type == flac.Picture {
				if existing, err := flacpicture.ParseFromMetaDataBlock(*blk); err == nil && existing.PictureType == flacpicture.PictureTypeFrontCover {
					continue
				}
			}
			newMeta = append(newMeta, blk)
		}
		newMeta = append(newMeta, &picBlock)
		f.Meta = newMeta
	}

	tmpPath := filePath + ".sonictag.tmp.flac"
	if err := f.Save(tmpPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, filePath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func writeTagsWithFFmpeg(filePath, ext string, meta models.TrackMetadata, coverBuf []byte) EmbedTagResult {
	bin := envcheck.ResolveFFmpegBin()
	if bin == "" {
		return EmbedTagResult{Embedded: false, Note: "未检测到 FFmpeg，跳过内嵌标签写入"}
	}

	tmpOut := filePath + ".sonictag.tmp" + ext
	canEmbedCover := len(coverBuf) > 0 && (ext == ".flac" || ext == ".m4a")
	tmpCover := ""
	if canEmbedCover {
		tmpCover = filePath + ".sonictag.cover.jpg"
		_ = os.WriteFile(tmpCover, coverBuf, 0o644)
		defer func() { _ = os.Remove(tmpCover) }()
	}

	buildArgs := func(withCover bool) []string {
		args := []string{"-y", "-i", filePath}
		if withCover && tmpCover != "" {
			args = append(args, "-i", tmpCover)
		}
		args = append(args, "-map", "0:a")
		if withCover && tmpCover != "" {
			args = append(args,
				"-map", "1:v",
				"-disposition:v:0", "attached_pic",
				"-metadata:s:v", "title=Album cover",
				"-metadata:s:v", "comment=Cover (front)",
			)
		}
		if meta.Title != nil {
			args = append(args, "-metadata", "title="+*meta.Title)
		}
		if meta.Artist != nil {
			args = append(args, "-metadata", "artist="+*meta.Artist)
		}
		if meta.AlbumArtist != nil {
			args = append(args, "-metadata", "album_artist="+*meta.AlbumArtist)
		} else if meta.Artist != nil {
			args = append(args, "-metadata", "album_artist="+*meta.Artist)
		}
		if meta.Album != nil {
			args = append(args, "-metadata", "album="+*meta.Album)
		}
		if meta.Year != nil {
			args = append(args, "-metadata", fmt.Sprintf("date=%d", *meta.Year))
		}
		if meta.TrackNumber != nil {
			args = append(args, "-metadata", fmt.Sprintf("track=%d", *meta.TrackNumber))
		}
		if meta.DiscNumber != nil {
			args = append(args, "-metadata", fmt.Sprintf("disc=%d", *meta.DiscNumber))
		}
		if meta.Genre != nil {
			args = append(args, "-metadata", "genre="+*meta.Genre)
		}
		if meta.Lyrics != nil {
			if trimmed := strings.TrimSpace(*meta.Lyrics); trimmed != "" {
				args = append(args, "-metadata", "lyrics="+trimmed)
			}
		}
		args = append(args, "-c", "copy", tmpOut)
		return args
	}

	ok := false
	ctx1, cancel1 := context.WithTimeout(context.Background(), 25*time.Second)
	if err := exec.CommandContext(ctx1, bin, buildArgs(tmpCover != "")...).Run(); err == nil {
		ok = true
	}
	cancel1()

	if !ok && tmpCover != "" {
		_ = os.Remove(tmpOut)
		ctx2, cancel2 := context.WithTimeout(context.Background(), 20*time.Second)
		if err := exec.CommandContext(ctx2, bin, buildArgs(false)...).Run(); err == nil {
			ok = true
		}
		cancel2()
	}

	if ok {
		if err := os.Rename(tmpOut, filePath); err == nil {
			return EmbedTagResult{Embedded: true}
		}
	}
	_ = os.Remove(tmpOut)
	return EmbedTagResult{Embedded: false, Note: "音频内嵌标签写入未成功，已保留原音频流"}
}

func WriteEmbeddedTags(filePath string, meta models.TrackMetadata, coverBuf []byte) EmbedTagResult {
	ext := strings.ToLower(filepath.Ext(filePath))
	switch ext {
	case ".mp3":
		if err := writeTagsMP3(filePath, meta, coverBuf); err == nil {
			return EmbedTagResult{Embedded: true}
		}
	case ".flac":
		if err := writeTagsFLAC(filePath, meta, coverBuf); err == nil {
			return EmbedTagResult{Embedded: true}
		}
	}

	switch ext {
	case ".flac", ".m4a", ".ogg", ".opus", ".aac", ".wav", ".mp3":
		return writeTagsWithFFmpeg(filePath, ext, meta, coverBuf)
	default:
		return EmbedTagResult{Embedded: false, Note: fmt.Sprintf("%s 格式暂不支持内嵌写入", strings.ToUpper(ext))}
	}
}

func escapeXML(value string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	)
	return r.Replace(value)
}

type SidecarOptions struct {
	WriteLyrics bool
	WriteCover  bool
	WriteNFO    bool
	TargetRoot  string
}

func WriteSidecarFiles(targetAudioPath string, meta models.TrackMetadata, coverBuf []byte, options SidecarOptions) error {
	dir := filepath.Dir(targetAudioPath)
	base := filepath.Base(targetAudioPath)
	baseName := strings.TrimSuffix(base, filepath.Ext(base))
	if baseName == "" {
		baseName = "track"
	}

	if options.WriteLyrics && meta.Lyrics != nil {
		if trimmed := strings.TrimSpace(*meta.Lyrics); trimmed != "" {
			if err := os.WriteFile(filepath.Join(dir, baseName+".lrc"), []byte(trimmed+"\n"), 0o644); err != nil {
				return err
			}
		}
	}

	if options.WriteCover && len(coverBuf) > 0 {
		coverPath := filepath.Join(dir, "cover.jpg")
		if _, err := os.Stat(coverPath); os.IsNotExist(err) {
			if err := os.WriteFile(coverPath, coverBuf, 0o644); err != nil {
				return err
			}
		}
	}

	if options.WriteNFO {
		lines := []string{
			`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`,
			"<song>",
		}
		if meta.Title != nil {
			lines = append(lines, "  <title>"+escapeXML(*meta.Title)+"</title>")
		}
		if meta.Artist != nil {
			lines = append(lines, "  <artist>"+escapeXML(*meta.Artist)+"</artist>")
		}
		if meta.AlbumArtist != nil {
			lines = append(lines, "  <albumartist>"+escapeXML(*meta.AlbumArtist)+"</albumartist>")
		}
		if meta.Album != nil {
			lines = append(lines, "  <album>"+escapeXML(*meta.Album)+"</album>")
		}
		if meta.Year != nil {
			lines = append(lines, fmt.Sprintf("  <year>%d</year>", *meta.Year))
		}
		if meta.TrackNumber != nil {
			lines = append(lines, fmt.Sprintf("  <track>%d</track>", *meta.TrackNumber))
		}
		if meta.DiscNumber != nil {
			lines = append(lines, fmt.Sprintf("  <disc>%d</disc>", *meta.DiscNumber))
		}
		if meta.Genre != nil {
			lines = append(lines, "  <genre>"+escapeXML(*meta.Genre)+"</genre>")
		}
		lines = append(lines, "</song>")
		if err := os.WriteFile(filepath.Join(dir, baseName+".nfo"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			return err
		}

		resolvedRoot := ""
		if options.TargetRoot != "" {
			if r, err := filepath.EvalSymlinks(options.TargetRoot); err == nil {
				resolvedRoot = filepath.Clean(r)
			} else {
				resolvedRoot = filepath.Clean(options.TargetRoot)
			}
		}
		resolvedDir := filepath.Clean(dir)
		if r, err := filepath.EvalSymlinks(dir); err == nil {
			resolvedDir = filepath.Clean(r)
		}
		albumDir := resolvedDir
		if discDirRe.MatchString(filepath.Base(resolvedDir)) {
			albumDir = filepath.Dir(resolvedDir)
		}
		artistDir := filepath.Dir(albumDir)

		isInsideSubdir := func(candidate string) bool {
			if resolvedRoot == "" {
				return true
			}
			rel, err := filepath.Rel(resolvedRoot, candidate)
			if err != nil {
				return false
			}
			return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
		}

		if meta.Album != nil && isInsideSubdir(albumDir) {
			albumArtist := meta.AlbumArtist
			if albumArtist == nil {
				albumArtist = meta.Artist
			}
			albumLines := []string{
				`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`,
				"<album>",
				"  <title>" + escapeXML(*meta.Album) + "</title>",
			}
			if meta.Year != nil {
				albumLines = append(albumLines, fmt.Sprintf("  <year>%d</year>", *meta.Year))
			}
			if meta.Genre != nil {
				albumLines = append(albumLines, "  <genre>"+escapeXML(*meta.Genre)+"</genre>")
			}
			if albumArtist != nil {
				albumLines = append(albumLines, "  <albumartist>"+escapeXML(*albumArtist)+"</albumartist>")
			}
			if meta.Artist != nil {
				albumLines = append(albumLines, "  <artist>"+escapeXML(*meta.Artist)+"</artist>")
			}
			albumLines = append(albumLines, "  <lockdata>false</lockdata>", "</album>")
			_ = os.WriteFile(filepath.Join(albumDir, "album.nfo"), []byte(strings.Join(albumLines, "\n")+"\n"), 0o644)
		}

		artName := meta.AlbumArtist
		if artName == nil {
			artName = meta.Artist
		}
		if artName != nil && isInsideSubdir(artistDir) && !pathmeta.IsDiscSubdir(filepath.Base(artistDir)) {
			artistLines := []string{
				`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`,
				"<artist>",
				"  <name>" + escapeXML(*artName) + "</name>",
				"  <sortname>" + escapeXML(*artName) + "</sortname>",
			}
			if meta.Genre != nil {
				artistLines = append(artistLines, "  <genre>"+escapeXML(*meta.Genre)+"</genre>")
			}
			artistLines = append(artistLines, "  <lockdata>false</lockdata>", "</artist>")
			_ = os.WriteFile(filepath.Join(artistDir, "artist.nfo"), []byte(strings.Join(artistLines, "\n")+"\n"), 0o644)
		}
	}

	return nil
}
