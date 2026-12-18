use chrono::Utc;
use once_cell::sync::Lazy;
use regex::Regex;
use std::path::Path;
use tokio::process::Command;

use crate::models::{EnvCheckItem, EnvironmentCapabilities, EnvironmentInfo};

static FFMPEG_VER_RE: Lazy<Regex> = Lazy::new(|| Regex::new(r"(?i)ffmpeg version\s+([^\s]+)").unwrap());

pub async fn check_ffmpeg() -> EnvCheckItem {
    let mut candidates: Vec<String> = Vec::new();
    if let Ok(env_path) = std::env::var("FFMPEG_PATH") {
        if !env_path.trim().is_empty() {
            candidates.push(env_path);
        }
    }
    candidates.push("/opt/homebrew/bin/ffmpeg".into());
    candidates.push("/usr/local/bin/ffmpeg".into());
    candidates.push("/usr/bin/ffmpeg".into());
    candidates.push("ffmpeg".into());

    for bin in candidates {
        if bin != "ffmpeg" && !Path::new(&bin).exists() {
            continue;
        }
        let output = tokio::time::timeout(
            std::time::Duration::from_secs(5),
            Command::new(&bin).arg("-version").output(),
        )
        .await;

        if let Ok(Ok(out)) = output {
            if out.status.success() {
                let stdout = String::from_utf8_lossy(&out.stdout);
                let first_line = stdout.lines().next().unwrap_or("").trim();
                let version = FFMPEG_VER_RE
                    .captures(first_line)
                    .map(|c| c[1].to_string())
                    .unwrap_or_else(|| "installed".to_string());

                let mut resolved_path = bin.clone();
                if bin == "ffmpeg" {
                    let which_cmd = if cfg!(windows) { "where" } else { "which" };
                    if let Ok(Ok(w_out)) = tokio::time::timeout(
                        std::time::Duration::from_secs(3),
                        Command::new(which_cmd).arg("ffmpeg").output(),
                    )
                    .await
                    {
                        if w_out.status.success() {
                            let p = String::from_utf8_lossy(&w_out.stdout)
                                .lines()
                                .next()
                                .unwrap_or("ffmpeg")
                                .trim()
                                .to_string();
                            if !p.is_empty() {
                                resolved_path = p;
                            }
                        }
                    }
                }

                return EnvCheckItem {
                    id: "ffmpeg".into(),
                    name: "FFmpeg".into(),
                    category: "binary".into(),
                    required: false,
                    status: "ok".into(),
                    version: Some(version),
                    path: Some(resolved_path),
                    description: "音频无损分轨与标签写入工具".into(),
                    features: vec![
                        "单文件整轨 CUE 专辑无损分轨整理".into(),
                        "FLAC / M4A / OGG / OPUS / WAV 音频内嵌标签写入".into(),
                    ],
                    unavailable_impact: vec![
                        "无法开启「写入音乐文件内部」模式，仅可使用外置文件模式".into(),
                        "无法对单文件整轨 CUE 专辑进行分轨整理".into(),
                    ],
                    detail: Some("已就绪，相关功能均可正常使用".into()),
                };
            }
        }
    }

    EnvCheckItem {
        id: "ffmpeg".into(),
        name: "FFmpeg".into(),
        category: "binary".into(),
        required: false,
        status: "warn".into(),
        version: None,
        path: None,
        description: "音频无损分轨与标签写入工具".into(),
        features: vec![
            "单文件整轨 CUE 专辑无损分轨整理".into(),
            "FLAC / M4A / OGG / OPUS / WAV 音频内嵌标签写入".into(),
        ],
        unavailable_impact: vec![
            "无法开启「写入音乐文件内部」模式，仅可使用外置文件模式".into(),
            "无法对单文件整轨 CUE 专辑进行分轨整理（普通单曲整理不受影响）".into(),
        ],
        detail: Some("未检测到 FFmpeg，以下功能暂时无法使用；安装后点击「重新检测」即可恢复".into()),
    }
}

pub async fn run_environment_checks() -> EnvironmentInfo {
    let ffmpeg = check_ffmpeg().await;
    let platform = match std::env::consts::OS {
        "macos" => "macOS".to_string(),
        "linux" => "Linux".to_string(),
        other => other.to_string(),
    };
    EnvironmentInfo {
        checked_at: Utc::now().to_rfc3339(),
        platform,
        arch: std::env::consts::ARCH.to_string(),
        node_version: format!("Rust {}", env!("CARGO_PKG_VERSION")),
        capabilities: EnvironmentCapabilities {
            ffmpeg: ffmpeg.status == "ok",
        },
        checks: vec![ffmpeg],
    }
}
