package envcheck

import (
	"context"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/MyFaith/sonictag/packages/server/internal/models"
)

var ffmpegVerRe = regexp.MustCompile(`(?i)ffmpeg version\s+([^\s]+)`)

func ResolveFFmpegBin() string {
	candidates := []string{}
	if envPath := strings.TrimSpace(os.Getenv("FFMPEG_PATH")); envPath != "" {
		candidates = append(candidates, envPath)
	}
	candidates = append(candidates,
		"/opt/homebrew/bin/ffmpeg",
		"/usr/local/bin/ffmpeg",
		"/usr/bin/ffmpeg",
		"ffmpeg",
	)
	for _, bin := range candidates {
		if bin != "ffmpeg" {
			if _, err := os.Stat(bin); err != nil {
				continue
			}
		} else {
			if _, err := exec.LookPath(bin); err != nil {
				continue
			}
		}
		return bin
	}
	return ""
}

func CheckFFmpeg() models.EnvCheckItem {
	features := []string{
		"单文件整轨 CUE 专辑无损分轨整理",
		"FLAC / M4A / OGG / OPUS / WAV 音频内嵌标签写入",
	}
	unavailable := []string{
		"无法开启「写入音乐文件内部」模式，仅可使用外置文件模式",
		"无法对单文件整轨 CUE 专辑进行分轨整理",
	}

	candidates := []string{}
	if envPath := strings.TrimSpace(os.Getenv("FFMPEG_PATH")); envPath != "" {
		candidates = append(candidates, envPath)
	}
	candidates = append(candidates,
		"/opt/homebrew/bin/ffmpeg",
		"/usr/local/bin/ffmpeg",
		"/usr/bin/ffmpeg",
		"ffmpeg",
	)

	for _, bin := range candidates {
		if bin != "ffmpeg" {
			if _, err := os.Stat(bin); err != nil {
				continue
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		out, err := exec.CommandContext(ctx, bin, "-version").Output()
		cancel()
		if err != nil {
			continue
		}
		lines := strings.Split(string(out), "\n")
		firstLine := ""
		if len(lines) > 0 {
			firstLine = strings.TrimSpace(lines[0])
		}
		ver := "installed"
		if m := ffmpegVerRe.FindStringSubmatch(firstLine); len(m) >= 2 {
			ver = m[1]
		}
		resolvedPath := bin
		if bin == "ffmpeg" {
			if lp, err := exec.LookPath("ffmpeg"); err == nil && lp != "" {
				resolvedPath = lp
			}
		}
		detail := "已就绪，相关功能均可正常使用"
		return models.EnvCheckItem{
			ID:                "ffmpeg",
			Name:              "FFmpeg",
			Category:          "binary",
			Required:          false,
			Status:            "ok",
			Version:           &ver,
			Path:              &resolvedPath,
			Description:       "音频无损分轨与标签写入工具",
			Features:          features,
			UnavailableImpact: unavailable,
			Detail:            &detail,
		}
	}

	detail := "未检测到 FFmpeg，以下功能暂时无法使用；安装后点击「重新检测」即可恢复"
	return models.EnvCheckItem{
		ID:          "ffmpeg",
		Name:        "FFmpeg",
		Category:    "binary",
		Required:    false,
		Status:      "warn",
		Version:     nil,
		Description: "音频无损分轨与标签写入工具",
		Features:    features,
		UnavailableImpact: []string{
			"无法开启「写入音乐文件内部」模式，仅可使用外置文件模式",
			"无法对单文件整轨 CUE 专辑进行分轨整理（普通单曲整理不受影响）",
		},
		Detail: &detail,
	}
}

func RunEnvironmentChecks() models.EnvironmentInfo {
	ffmpeg := CheckFFmpeg()
	platform := runtime.GOOS
	switch platform {
	case "darwin":
		platform = "macOS"
	case "linux":
		platform = "Linux"
	}
	return models.EnvironmentInfo{
		CheckedAt:   time.Now().UTC().Format(time.RFC3339Nano),
		Platform:    platform,
		Arch:        runtime.GOARCH,
		NodeVersion: "Go " + strings.TrimPrefix(runtime.Version(), "go"),
		Capabilities: models.EnvironmentCapabilities{
			FFmpeg: ffmpeg.Status == "ok",
		},
		Checks: []models.EnvCheckItem{ffmpeg},
	}
}
