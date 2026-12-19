package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/MyFaith/sonictag/packages/server/internal/models"
)

type AiTrackHint struct {
	Index  int
	Title  string
	Artist *string
	Album  *string
}

type AiAlbumRecognitionResult struct {
	Artist *string
	Album  *string
	Tracks []AiTrackHint
}

type AiDebugOutcome struct {
	Endpoint   string
	Model      string
	DurationMs int64
	RawReply   *string
	Error      *string
}

type AiResolutionOutcome struct {
	Result *AiAlbumRecognitionResult
	Debug  AiDebugOutcome
}

var (
	versionedPathRe = regexp.MustCompile(`(?i)/v\d+(?:alpha|beta)?$`)
	fencedJSONRe    = regexp.MustCompile("(?is)```(?:json)?\\s*([\\s\\S]*?)```")
	reasoningErrRe  = regexp.MustCompile(`(?i)reasoning|thinking|effort|unknown|unrecognized|unsupported|extra_forbidden`)
)

func ResolveAiEndpoint(baseURL, apiType string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmed == "" {
		return "", fmt.Errorf("请先填写请求的 URL")
	}
	suffix := "/chat/completions"
	switch apiType {
	case "anthropic":
		suffix = "/messages"
	case "openai-responses":
		suffix = "/responses"
	}
	if strings.HasSuffix(trimmed, suffix) {
		return trimmed, nil
	}
	if versionedPathRe.MatchString(trimmed) {
		return trimmed + suffix, nil
	}
	return trimmed + "/v1" + suffix, nil
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

func CallAiModel(cfg models.AiSettings, systemPrompt, userPrompt string, timeoutMs int) (string, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return "", fmt.Errorf("请先填写 API Key")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return "", fmt.Errorf("请先填写模型名称")
	}

	endpoint, err := ResolveAiEndpoint(cfg.BaseURL, cfg.APIType)
	if err != nil {
		return "", err
	}

	var baseBody map[string]any
	var extraKey string
	var extraVal any

	switch cfg.APIType {
	case "anthropic":
		baseBody = map[string]any{
			"model":       strings.TrimSpace(cfg.Model),
			"max_tokens":  2048,
			"temperature": 0.2,
			"system":      systemPrompt,
			"messages":    []map[string]string{{"role": "user", "content": userPrompt}},
		}
		extraKey = "thinking"
		extraVal = map[string]string{"type": "disabled"}
	case "openai-responses":
		baseBody = map[string]any{
			"model":        strings.TrimSpace(cfg.Model),
			"instructions": systemPrompt,
			"input":        userPrompt,
		}
		extraKey = "reasoning"
		extraVal = map[string]string{"effort": "none"}
	default:
		baseBody = map[string]any{
			"model":       strings.TrimSpace(cfg.Model),
			"temperature": 0.2,
			"messages": []map[string]string{
				{"role": "system", "content": systemPrompt},
				{"role": "user", "content": userPrompt},
			},
		}
		extraKey = "reasoning_effort"
		extraVal = "none"
	}

	bodyWithExtra := make(map[string]any, len(baseBody)+1)
	for k, v := range baseBody {
		bodyWithExtra[k] = v
	}
	bodyWithExtra[extraKey] = extraVal

	client := &http.Client{Timeout: time.Duration(timeoutMs) * time.Millisecond}
	send := func(body map[string]any) (int, string, error) {
		payload, err := json.Marshal(body)
		if err != nil {
			return 0, "", err
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutMs)*time.Millisecond)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
		if err != nil {
			return 0, "", err
		}
		req.Header.Set("Content-Type", "application/json")
		if cfg.APIType == "anthropic" {
			req.Header.Set("x-api-key", strings.TrimSpace(cfg.APIKey))
			req.Header.Set("anthropic-version", "2023-06-01")
		} else {
			req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(cfg.APIKey))
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0, "", err
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		return resp.StatusCode, string(raw), nil
	}

	status, rawText, err := send(bodyWithExtra)
	if err != nil {
		return "", err
	}
	if status == http.StatusBadRequest && reasoningErrRe.MatchString(rawText) {
		status, rawText, err = send(baseBody)
		if err != nil {
			return "", err
		}
	}

	if status < 200 || status >= 300 {
		detail := truncateRunes(rawText, 240)
		var parsed map[string]any
		if json.Unmarshal([]byte(rawText), &parsed) == nil {
			if e, ok := parsed["error"].(string); ok && e != "" {
				detail = e
			} else if eo, ok := parsed["error"].(map[string]any); ok {
				if msg, ok := eo["message"].(string); ok && msg != "" {
					detail = msg
				}
			} else if msg, ok := parsed["message"].(string); ok && msg != "" {
				detail = msg
			}
		}
		return "", fmt.Errorf("AI 请求失败 (HTTP %d): %s", status, detail)
	}

	var data map[string]any
	if err := json.Unmarshal([]byte(rawText), &data); err != nil {
		return "", err
	}

	if cfg.APIType == "anthropic" {
		if arr, ok := data["content"].([]any); ok {
			for _, item := range arr {
				if obj, ok := item.(map[string]any); ok && obj["type"] == "text" {
					if text, ok := obj["text"].(string); ok {
						return strings.TrimSpace(text), nil
					}
				}
			}
		}
		return "", nil
	}

	if cfg.APIType == "openai-responses" {
		if ot, ok := data["output_text"].(string); ok && strings.TrimSpace(ot) != "" {
			return strings.TrimSpace(ot), nil
		}
		if arr, ok := data["output"].([]any); ok {
			for _, item := range arr {
				obj, ok := item.(map[string]any)
				if !ok || obj["type"] == "reasoning" {
					continue
				}
				if content, ok := obj["content"].([]any); ok {
					for _, part := range content {
						if po, ok := part.(map[string]any); ok {
							if text, ok := po["text"].(string); ok {
								return strings.TrimSpace(text), nil
							}
						}
					}
				}
			}
		}
		return "", nil
	}

	if choices, ok := data["choices"].([]any); ok && len(choices) > 0 {
		if c0, ok := choices[0].(map[string]any); ok {
			if msg, ok := c0["message"].(map[string]any); ok {
				if text, ok := msg["content"].(string); ok {
					return strings.TrimSpace(text), nil
				}
			}
		}
	}
	return "", nil
}

func TestAiConnection(cfg models.AiSettings) (string, string, error) {
	endpoint, err := ResolveAiEndpoint(cfg.BaseURL, cfg.APIType)
	if err != nil {
		return "", "", err
	}
	reply, err := CallAiModel(cfg, "You are a concise assistant.", "Reply with exactly: OK", 15000)
	if err != nil {
		return "", "", err
	}
	if reply == "" {
		reply = "OK"
	}
	return endpoint, reply, nil
}

func ExtractJSONObject(text string) (map[string]any, error) {
	candidate := strings.TrimSpace(text)
	if m := fencedJSONRe.FindStringSubmatch(text); len(m) >= 2 {
		candidate = strings.TrimSpace(m[1])
	}
	start := strings.Index(candidate, "{")
	end := strings.LastIndex(candidate, "}")
	if start >= 0 && end > start {
		candidate = candidate[start : end+1]
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(candidate), &out); err != nil {
		return nil, err
	}
	return out, nil
}

func trimNonEmptyPtr(v any) *string {
	s, ok := v.(string)
	if !ok {
		return nil
	}
	t := strings.TrimSpace(s)
	if t == "" {
		return nil
	}
	return &t
}

func ResolveTracksWithAi(cfg models.AiSettings, tracks []models.TrackRecord, folderHint string) AiResolutionOutcome {
	started := time.Now()
	endpoint, err := ResolveAiEndpoint(cfg.BaseURL, cfg.APIType)
	if err != nil {
		endpoint = cfg.BaseURL
	}

	if !cfg.Enabled || strings.TrimSpace(cfg.APIKey) == "" || strings.TrimSpace(cfg.Model) == "" || len(tracks) == 0 {
		msg := "AI 未启用或配置不完整"
		return AiResolutionOutcome{
			Debug: AiDebugOutcome{
				Endpoint: endpoint,
				Model:    cfg.Model,
				Error:    &msg,
			},
		}
	}

	systemPrompt := strings.Join([]string{
		"你是一个专业的音乐曲库元数据识别助手。",
		"用户会提供本地音乐文件夹名以及曲目列表（包含文件名、原始标签、音轨号和时长）。",
		"原始标签可能存在：英文意译歌名（如港台 SACD 抓轨把中文歌翻成英文）、英文艺名（如 Alan Tam 实为 谭咏麟）、繁体中文、格式标签（[FLAC]/[24-88]）或音轨编号杂乱。",
		"请结合文件夹名、艺人、专辑名、音轨顺序与每首歌时长，推断出每首歌曲最准确的标准发行名称（若原曲为中文/粤语/日语歌曲，请还原为其标准原版歌名与艺人名，以便后续去网易云/QQ音乐等平台精确检索）。",
		"必须只输出合法 JSON，不要包含多余解释，格式如下：",
		`{"artist":"标准艺人名","album":"标准专辑名","tracks":[{"index":0,"title":"标准歌名","artist":"标准艺人名","album":"标准专辑名"}]}`,
	}, "\n")

	var lines []string
	if folderHint != "" {
		lines = append(lines, "文件夹名: "+folderHint)
	}
	lines = append(lines, "曲目列表:")
	for idx, t := range tracks {
		dur := "未知时长"
		if t.OriginalMeta.Duration != nil {
			dur = fmt.Sprintf("%ds", *t.OriginalMeta.Duration)
		}
		trk := "-"
		if t.OriginalMeta.TrackNumber != nil {
			trk = fmt.Sprintf("#%d", *t.OriginalMeta.TrackNumber)
		}
		lines = append(lines, fmt.Sprintf(
			`%d. 文件="%s" | 标题="%s" | 歌手="%s" | 专辑="%s" | 音轨=%s | 时长=%s`,
			idx, t.FileName,
			models.DerefStr(t.OriginalMeta.Title),
			models.DerefStr(t.OriginalMeta.Artist),
			models.DerefStr(t.OriginalMeta.Album),
			trk, dur,
		))
	}

	raw, callErr := CallAiModel(cfg, systemPrompt, strings.Join(lines, "\n"), 45000)
	durationMs := time.Since(started).Milliseconds()
	if callErr != nil {
		msg := callErr.Error()
		return AiResolutionOutcome{
			Debug: AiDebugOutcome{
				Endpoint:   endpoint,
				Model:      cfg.Model,
				DurationMs: durationMs,
				Error:      &msg,
			},
		}
	}

	truncated := truncateRunes(raw, 2000)
	parsed, parseErr := ExtractJSONObject(raw)
	if parseErr != nil {
		msg := parseErr.Error()
		return AiResolutionOutcome{
			Debug: AiDebugOutcome{
				Endpoint:   endpoint,
				Model:      cfg.Model,
				DurationMs: durationMs,
				RawReply:   &truncated,
				Error:      &msg,
			},
		}
	}

	hints := []AiTrackHint{}
	if arr, ok := parsed["tracks"].([]any); ok {
		for _, item := range arr {
			obj, ok := item.(map[string]any)
			if !ok {
				continue
			}
			idxF, ok := obj["index"].(float64)
			if !ok {
				continue
			}
			idx := int(idxF)
			if idx < 0 || idx >= len(tracks) {
				continue
			}
			titlePtr := trimNonEmptyPtr(obj["title"])
			if titlePtr == nil {
				continue
			}
			hints = append(hints, AiTrackHint{
				Index:  idx,
				Title:  *titlePtr,
				Artist: trimNonEmptyPtr(obj["artist"]),
				Album:  trimNonEmptyPtr(obj["album"]),
			})
		}
	}

	return AiResolutionOutcome{
		Result: &AiAlbumRecognitionResult{
			Artist: trimNonEmptyPtr(parsed["artist"]),
			Album:  trimNonEmptyPtr(parsed["album"]),
			Tracks: hints,
		},
		Debug: AiDebugOutcome{
			Endpoint:   endpoint,
			Model:      cfg.Model,
			DurationMs: durationMs,
			RawReply:   &truncated,
		},
	}
}
