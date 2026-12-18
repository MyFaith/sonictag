use anyhow::{bail, Result};
use once_cell::sync::Lazy;
use regex::Regex;
use serde_json::{json, Value};
use std::time::{Duration, Instant};

use crate::models::{AiSettings, TrackRecord};

#[derive(Debug, Clone)]
pub struct AiTrackHint {
    pub index: usize,
    pub title: String,
    pub artist: Option<String>,
    pub album: Option<String>,
}

#[derive(Debug, Clone)]
pub struct AiAlbumRecognitionResult {
    pub artist: Option<String>,
    pub album: Option<String>,
    pub tracks: Vec<AiTrackHint>,
}

#[derive(Debug, Clone)]
pub struct AiDebugOutcome {
    pub endpoint: String,
    pub model: String,
    pub duration_ms: u64,
    pub raw_reply: Option<String>,
    pub error: Option<String>,
}

pub struct AiResolutionOutcome {
    pub result: Option<AiAlbumRecognitionResult>,
    pub debug: AiDebugOutcome,
}

static VERSIONED_PATH_RE: Lazy<Regex> =
    Lazy::new(|| Regex::new(r"(?i)/v\d+(?:alpha|beta)?$").unwrap());
static FENCED_JSON_RE: Lazy<Regex> =
    Lazy::new(|| Regex::new(r"(?is)```(?:json)?\s*([\s\S]*?)```").unwrap());
static REASONING_ERR_RE: Lazy<Regex> = Lazy::new(|| {
    Regex::new(r"(?i)reasoning|thinking|effort|unknown|unrecognized|unsupported|extra_forbidden")
        .unwrap()
});

pub fn resolve_ai_endpoint(base_url: &str, api_type: &str) -> Result<String> {
    let trimmed = base_url.trim().trim_end_matches('/');
    if trimmed.is_empty() {
        bail!("请先填写请求的 URL");
    }
    let suffix = match api_type {
        "anthropic" => "/messages",
        "openai-responses" => "/responses",
        _ => "/chat/completions",
    };
    if trimmed.ends_with(suffix) {
        return Ok(trimmed.to_string());
    }
    if VERSIONED_PATH_RE.is_match(trimmed) {
        return Ok(format!("{}{}", trimmed, suffix));
    }
    Ok(format!("{}/v1{}", trimmed, suffix))
}

pub async fn call_ai_model(
    ai: &AiSettings,
    system_prompt: &str,
    user_prompt: &str,
    timeout_ms: u64,
) -> Result<String> {
    if ai.api_key.trim().is_empty() {
        bail!("请先填写 API Key");
    }
    if ai.model.trim().is_empty() {
        bail!("请先填写模型名称");
    }

    let endpoint = resolve_ai_endpoint(&ai.base_url, &ai.api_type)?;
    let client = reqwest::Client::builder()
        .timeout(Duration::from_millis(timeout_ms))
        .build()?;

    let base_body: Value;
    let extra_key: &str;
    let extra_val: Value;

    if ai.api_type == "anthropic" {
        base_body = json!({
            "model": ai.model.trim(),
            "max_tokens": 2048,
            "temperature": 0.2,
            "system": system_prompt,
            "messages": [{ "role": "user", "content": user_prompt }],
        });
        extra_key = "thinking";
        extra_val = json!({ "type": "disabled" });
    } else if ai.api_type == "openai-responses" {
        base_body = json!({
            "model": ai.model.trim(),
            "instructions": system_prompt,
            "input": user_prompt,
        });
        extra_key = "reasoning";
        extra_val = json!({ "effort": "none" });
    } else {
        base_body = json!({
            "model": ai.model.trim(),
            "temperature": 0.2,
            "messages": [
                { "role": "system", "content": system_prompt },
                { "role": "user", "content": user_prompt },
            ],
        });
        extra_key = "reasoning_effort";
        extra_val = json!("none");
    }

    let mut body_with_extra = base_body.clone();
    if let Some(obj) = body_with_extra.as_object_mut() {
        obj.insert(extra_key.to_string(), extra_val);
    }

    let send_req = |body: &Value| {
        let mut req = client
            .post(&endpoint)
            .header("Content-Type", "application/json");
        if ai.api_type == "anthropic" {
            req = req
                .header("x-api-key", ai.api_key.trim())
                .header("anthropic-version", "2023-06-01");
        } else {
            req = req.header("Authorization", format!("Bearer {}", ai.api_key.trim()));
        }
        req.json(body).send()
    };

    let mut res = send_req(&body_with_extra).await?;
    let mut status = res.status();
    let mut raw_text = res.text().await.unwrap_or_default();

    if status.as_u16() == 400 && REASONING_ERR_RE.is_match(&raw_text) {
        res = send_req(&base_body).await?;
        status = res.status();
        raw_text = res.text().await.unwrap_or_default();
    }

    if !status.is_success() {
        let mut err_detail: String = raw_text.chars().take(240).collect();
        if let Ok(parsed) = serde_json::from_str::<Value>(&raw_text) {
            if let Some(s) = parsed.get("error").and_then(|v| v.as_str()) {
                err_detail = s.to_string();
            } else if let Some(s) = parsed
                .get("error")
                .and_then(|v| v.get("message"))
                .and_then(|v| v.as_str())
            {
                err_detail = s.to_string();
            } else if let Some(s) = parsed.get("message").and_then(|v| v.as_str()) {
                err_detail = s.to_string();
            }
        }
        bail!("AI 请求失败 (HTTP {}): {}", status.as_u16(), err_detail);
    }

    let data: Value = serde_json::from_str(&raw_text)?;
    if ai.api_type == "anthropic" {
        if let Some(arr) = data.get("content").and_then(|v| v.as_array()) {
            for item in arr {
                if item.get("type").and_then(|v| v.as_str()) == Some("text") {
                    if let Some(text) = item.get("text").and_then(|v| v.as_str()) {
                        return Ok(text.trim().to_string());
                    }
                }
            }
        }
        return Ok(String::new());
    }

    if ai.api_type == "openai-responses" {
        if let Some(s) = data.get("output_text").and_then(|v| v.as_str()) {
            if !s.trim().is_empty() {
                return Ok(s.trim().to_string());
            }
        }
        if let Some(arr) = data.get("output").and_then(|v| v.as_array()) {
            for item in arr {
                if item.get("type").and_then(|v| v.as_str()) == Some("reasoning") {
                    continue;
                }
                if let Some(content) = item.get("content").and_then(|v| v.as_array()) {
                    for part in content {
                        if let Some(text) = part.get("text").and_then(|v| v.as_str()) {
                            return Ok(text.trim().to_string());
                        }
                    }
                }
            }
        }
        return Ok(String::new());
    }

    let content = data
        .get("choices")
        .and_then(|v| v.as_array())
        .and_then(|a| a.first())
        .and_then(|c| c.get("message"))
        .and_then(|m| m.get("content"))
        .and_then(|s| s.as_str())
        .unwrap_or("");
    Ok(content.trim().to_string())
}

pub async fn test_ai_connection(ai: &AiSettings) -> Result<(String, String)> {
    let endpoint = resolve_ai_endpoint(&ai.base_url, &ai.api_type)?;
    let reply = call_ai_model(ai, "You are a concise assistant.", "Reply with exactly: OK", 15000).await?;
    Ok((
        endpoint,
        if reply.is_empty() {
            "OK".to_string()
        } else {
            reply
        },
    ))
}

pub fn extract_json_object(text: &str) -> Result<Value> {
    let candidate = FENCED_JSON_RE
        .captures(text)
        .and_then(|caps| caps.get(1))
        .map(|m| m.as_str().trim())
        .unwrap_or_else(|| text.trim());
    if let (Some(start), Some(end)) = (candidate.find('{'), candidate.rfind('}')) {
        if end > start {
            return Ok(serde_json::from_str(&candidate[start..=end])?);
        }
    }
    Ok(serde_json::from_str(candidate)?)
}

pub async fn resolve_tracks_with_ai(
    ai: &AiSettings,
    tracks: &[TrackRecord],
    folder_hint: Option<&str>,
) -> AiResolutionOutcome {
    let started = Instant::now();
    let endpoint = resolve_ai_endpoint(&ai.base_url, &ai.api_type)
        .unwrap_or_else(|_| ai.base_url.clone());

    if !ai.enabled || ai.api_key.trim().is_empty() || ai.model.trim().is_empty() || tracks.is_empty() {
        return AiResolutionOutcome {
            result: None,
            debug: AiDebugOutcome {
                endpoint,
                model: ai.model.clone(),
                duration_ms: 0,
                raw_reply: None,
                error: Some("AI 未启用或配置不完整".into()),
            },
        };
    }

    let system_prompt = [
        "你是一个专业的音乐曲库元数据识别助手。",
        "用户会提供本地音乐文件夹名以及曲目列表（包含文件名、原始标签、音轨号和时长）。",
        "原始标签可能存在：英文意译歌名（如港台 SACD 抓轨把中文歌翻成英文）、英文艺名（如 Alan Tam 实为 谭咏麟）、繁体中文、格式标签（[FLAC]/[24-88]）或音轨编号杂乱。",
        "请结合文件夹名、艺人、专辑名、音轨顺序与每首歌时长，推断出每首歌曲最准确的标准发行名称（若原曲为中文/粤语/日语歌曲，请还原为其标准原版歌名与艺人名，以便后续去网易云/QQ音乐等平台精确检索）。",
        "必须只输出合法 JSON，不要包含多余解释，格式如下：",
        r#"{"artist":"标准艺人名","album":"标准专辑名","tracks":[{"index":0,"title":"标准歌名","artist":"标准艺人名","album":"标准专辑名"}]}"#,
    ]
    .join("\n");

    let mut prompt_lines = Vec::new();
    if let Some(fh) = folder_hint {
        if !fh.is_empty() {
            prompt_lines.push(format!("文件夹名: {}", fh));
        }
    }
    prompt_lines.push("曲目列表:".to_string());
    for (idx, t) in tracks.iter().enumerate() {
        let dur = t
            .original_meta
            .duration
            .map(|d| format!("{}s", d))
            .unwrap_or_else(|| "未知时长".to_string());
        let trk = t
            .original_meta
            .track_number
            .map(|n| format!("#{}", n))
            .unwrap_or_else(|| "-".to_string());
        prompt_lines.push(format!(
            "{}. 文件=\"{}\" | 标题=\"{}\" | 歌手=\"{}\" | 专辑=\"{}\" | 音轨={} | 时长={}",
            idx,
            t.file_name,
            t.original_meta.title.as_deref().unwrap_or(""),
            t.original_meta.artist.as_deref().unwrap_or(""),
            t.original_meta.album.as_deref().unwrap_or(""),
            trk,
            dur
        ));
    }
    let user_prompt = prompt_lines.join("\n");

    match call_ai_model(ai, &system_prompt, &user_prompt, 45000).await {
        Ok(raw) => {
            let duration_ms = started.elapsed().as_millis() as u64;
            match extract_json_object(&raw) {
                Ok(parsed) => {
                    let mut result_tracks = Vec::new();
                    if let Some(arr) = parsed.get("tracks").and_then(|v| v.as_array()) {
                        for item in arr {
                            let idx_opt = item.get("index").and_then(|v| v.as_u64());
                            let title = item
                                .get("title")
                                .and_then(|v| v.as_str())
                                .map(str::trim)
                                .unwrap_or("");
                            if let Some(idx_u64) = idx_opt {
                                let idx = idx_u64 as usize;
                                if idx < tracks.len() && !title.is_empty() {
                                    result_tracks.push(AiTrackHint {
                                        index: idx,
                                        title: title.to_string(),
                                        artist: item
                                            .get("artist")
                                            .and_then(|v| v.as_str())
                                            .map(str::trim)
                                            .filter(|s| !s.is_empty())
                                            .map(ToString::to_string),
                                        album: item
                                            .get("album")
                                            .and_then(|v| v.as_str())
                                            .map(str::trim)
                                            .filter(|s| !s.is_empty())
                                            .map(ToString::to_string),
                                    });
                                }
                            }
                        }
                    }

                    AiResolutionOutcome {
                        result: Some(AiAlbumRecognitionResult {
                            artist: parsed
                                .get("artist")
                                .and_then(|v| v.as_str())
                                .map(str::trim)
                                .filter(|s| !s.is_empty())
                                .map(ToString::to_string),
                            album: parsed
                                .get("album")
                                .and_then(|v| v.as_str())
                                .map(str::trim)
                                .filter(|s| !s.is_empty())
                                .map(ToString::to_string),
                            tracks: result_tracks,
                        }),
                        debug: AiDebugOutcome {
                            endpoint,
                            model: ai.model.clone(),
                            duration_ms,
                            raw_reply: Some(raw.chars().take(2000).collect()),
                            error: None,
                        },
                    }
                }
                Err(e) => AiResolutionOutcome {
                    result: None,
                    debug: AiDebugOutcome {
                        endpoint,
                        model: ai.model.clone(),
                        duration_ms,
                        raw_reply: Some(raw.chars().take(2000).collect()),
                        error: Some(e.to_string()),
                    },
                },
            }
        }
        Err(e) => AiResolutionOutcome {
            result: None,
            debug: AiDebugOutcome {
                endpoint,
                model: ai.model.clone(),
                duration_ms: started.elapsed().as_millis() as u64,
                raw_reply: None,
                error: Some(e.to_string()),
            },
        },
    }
}
