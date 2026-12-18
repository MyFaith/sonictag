use chrono::{Duration as ChronoDuration, Utc};
use notify::{Event, RecommendedWatcher, RecursiveMode, Watcher};
use std::collections::HashSet;
use std::path::Path;
use std::sync::{Arc, Mutex};
use tokio::sync::Notify;
use tokio::task::JoinHandle;
use tokio::time::{sleep, Duration};

use crate::db::{AppDatabase, TrackListFilters};
use crate::events::EventHub;
use crate::models::{AutomationRuntimeStatus, TrackRecord};
use crate::organizer::organize_batch_tracks;
use crate::scanner::{is_audio_ext, run_incremental_scan};
use crate::scraper::manager::scrape_batch_tracks;

fn is_media_or_cue_path(path: &Path) -> bool {
    match path.extension().and_then(|s| s.to_str()) {
        None => true, // directory
        Some(ext) => {
            let dotted = format!(".{}", ext.to_lowercase());
            dotted == ".cue" || is_audio_ext(&dotted)
        }
    }
}

fn get_track_score(track: &TrackRecord) -> i64 {
    if let Some(first) = track.candidates.first() {
        return first.score as i64;
    }
    if track.scraped_meta.is_some() {
        100
    } else {
        0
    }
}

fn track_has_cover(track: &TrackRecord) -> bool {
    track
        .scraped_meta
        .as_ref()
        .and_then(|m| m.cover_url.as_ref())
        .is_some()
        || track.original_meta.cover_url.is_some()
        || track.original_meta.has_embedded_cover.unwrap_or(false)
}

fn track_has_lyrics(track: &TrackRecord) -> bool {
    track
        .scraped_meta
        .as_ref()
        .and_then(|m| m.lyrics.as_deref())
        .map(|s| !s.trim().is_empty())
        .unwrap_or(false)
        || track
            .original_meta
            .lyrics
            .as_deref()
            .map(|s| !s.trim().is_empty())
            .unwrap_or(false)
}

struct AutomationInner {
    started: bool,
    running: bool,
    watching: bool,
    watch_dir: Option<String>,
    last_run_at: Option<String>,
    last_result: Option<String>,
    next_scheduled_at: Option<String>,
    watcher: Option<RecommendedWatcher>,
    poll_handle: Option<JoinHandle<()>>,
    debounce_handle: Option<JoinHandle<()>>,
    startup_handle: Option<JoinHandle<()>>,
}

#[derive(Clone)]
pub struct AutomationManager {
    db: AppDatabase,
    events: EventHub,
    inner: Arc<Mutex<AutomationInner>>,
    debounce_notify: Arc<Notify>,
}

impl AutomationManager {
    pub fn new(db: AppDatabase, events: EventHub) -> Self {
        Self {
            db,
            events,
            inner: Arc::new(Mutex::new(AutomationInner {
                started: false,
                running: false,
                watching: false,
                watch_dir: None,
                last_run_at: None,
                last_result: None,
                next_scheduled_at: None,
                watcher: None,
                poll_handle: None,
                debounce_handle: None,
                startup_handle: None,
            })),
            debounce_notify: Arc::new(Notify::new()),
        }
    }

    pub fn start(&self) {
        {
            let mut inner = self.inner.lock().unwrap();
            inner.started = true;
        }
        self.reload();

        let settings = self.db.get_settings();
        if settings.automation.enabled
            && settings.automation.auto_scan.enabled
            && settings.automation.auto_scan.run_on_startup
            && !settings.source_dir.trim().is_empty()
        {
            let mgr = self.clone();
            let handle = tokio::spawn(async move {
                sleep(Duration::from_secs(2)).await;
                mgr.trigger_pipeline("启动自动检测", false).await;
            });
            let mut inner = self.inner.lock().unwrap();
            inner.startup_handle = Some(handle);
        }
    }

    pub fn stop(&self) {
        let mut inner = self.inner.lock().unwrap();
        inner.started = false;
        Self::clear_locked(&mut inner);
    }

    fn clear_locked(inner: &mut AutomationInner) {
        inner.watcher = None;
        inner.watching = false;
        inner.watch_dir = None;
        inner.next_scheduled_at = None;
        if let Some(h) = inner.poll_handle.take() {
            h.abort();
        }
        if let Some(h) = inner.debounce_handle.take() {
            h.abort();
        }
        if let Some(h) = inner.startup_handle.take() {
            h.abort();
        }
    }

    pub fn reload(&self) {
        let mut inner = self.inner.lock().unwrap();
        Self::clear_locked(&mut inner);
        if !inner.started {
            return;
        }

        let settings = self.db.get_settings();
        let auto = &settings.automation;
        if !auto.enabled || !auto.auto_scan.enabled || settings.source_dir.trim().is_empty() {
            return;
        }

        let mode = auto.auto_scan.mode.as_str();
        let settle_delay = auto.auto_scan.settle_delay_seconds.max(3) as u64;
        let interval_mins = auto.auto_scan.interval_minutes.max(1);

        // 1. Filesystem watcher
        if (mode == "watch" || mode == "both") && Path::new(&settings.source_dir).exists() {
            let notify_tx = self.debounce_notify.clone();
            let watcher_res = notify::recommended_watcher(move |res: notify::Result<Event>| {
                if let Ok(event) = res {
                    let relevant = event.paths.is_empty()
                        || event.paths.iter().any(|p| is_media_or_cue_path(p));
                    if relevant {
                        notify_tx.notify_one();
                    }
                }
            });

            if let Ok(mut watcher) = watcher_res {
                if watcher
                    .watch(Path::new(&settings.source_dir), RecursiveMode::Recursive)
                    .is_ok()
                {
                    inner.watcher = Some(watcher);
                    inner.watching = true;
                    inner.watch_dir = Some(settings.source_dir.clone());

                    let mgr = self.clone();
                    let notify_rx = self.debounce_notify.clone();
                    inner.debounce_handle = Some(tokio::spawn(async move {
                        loop {
                            notify_rx.notified().await;
                            // Wait for settle_delay without further notifications
                            loop {
                                tokio::select! {
                                    _ = sleep(Duration::from_secs(settle_delay)) => break,
                                    _ = notify_rx.notified() => continue,
                                }
                            }
                            mgr.trigger_pipeline("检测到源目录文件变更", false).await;
                        }
                    }));
                }
            }
        }

        // 2. Periodic poll timer
        if mode == "poll" || mode == "both" {
            let interval_secs = (interval_mins * 60) as u64;
            inner.next_scheduled_at =
                Some((Utc::now() + ChronoDuration::seconds(interval_secs as i64)).to_rfc3339());
            let mgr = self.clone();
            inner.poll_handle = Some(tokio::spawn(async move {
                loop {
                    sleep(Duration::from_secs(interval_secs)).await;
                    {
                        let mut guard = mgr.inner.lock().unwrap();
                        guard.next_scheduled_at = Some(
                            (Utc::now() + ChronoDuration::seconds(interval_secs as i64))
                                .to_rfc3339(),
                        );
                    }
                    mgr.trigger_pipeline("定时轮询检测", false).await;
                }
            }));
        }
    }

    pub fn get_status(&self) -> AutomationRuntimeStatus {
        let settings = self.db.get_settings();
        let inner = self.inner.lock().unwrap();
        AutomationRuntimeStatus {
            enabled: settings.automation.enabled,
            running: inner.running,
            watching: inner.watching,
            watch_dir: inner.watch_dir.clone(),
            last_run_at: inner.last_run_at.clone(),
            last_result: inner.last_result.clone(),
            next_scheduled_at: inner.next_scheduled_at.clone(),
        }
    }

    pub async fn run_now(&self) -> AutomationRuntimeStatus {
        self.trigger_pipeline("手动立即执行", false).await;
        self.get_status()
    }

    pub async fn trigger_pipeline(&self, reason: &str, ignore_master_switch: bool) {
        let settings = self.db.get_settings();
        let auto = &settings.automation;
        if !ignore_master_switch && !auto.enabled {
            return;
        }

        {
            let mut inner = self.inner.lock().unwrap();
            if inner.running || self.events.has_batch_task(None) {
                inner.last_run_at = Some(Utc::now().to_rfc3339());
                inner.last_result = Some(format!("{}：已有任务正在运行，跳过本次执行", reason));
                return;
            }
            if !auto.auto_scan.enabled && !auto.auto_scrape.enabled && !auto.auto_organize.enabled {
                inner.last_run_at = Some(Utc::now().to_rfc3339());
                inner.last_result = Some(format!("{}：未启用任何自动化步骤", reason));
                return;
            }
            inner.running = true;
        }

        let mut summary_parts: Vec<String> = Vec::new();
        let run_result: anyhow::Result<()> = async {
            let mut newly_added_ids: Vec<String> = Vec::new();
            let mut scraped_target_ids: Vec<String> = Vec::new();

            // Step 1: Auto Scan
            if auto.auto_scan.enabled {
                if settings.source_dir.trim().is_empty() {
                    summary_parts.push("跳过扫描（未配置源目录）".into());
                } else {
                    let before_ids: HashSet<String> = self
                        .db
                        .list_tracks(&TrackListFilters::default())
                        .into_iter()
                        .map(|t| t.id)
                        .collect();
                    let scan_res = run_incremental_scan(&self.db, &self.events).await?;
                    let after_tracks = self.db.list_tracks(&TrackListFilters::default());
                    newly_added_ids = after_tracks
                        .into_iter()
                        .filter(|t| !before_ids.contains(&t.id) && t.status == "pending_scrape")
                        .map(|t| t.id)
                        .collect();

                    if !newly_added_ids.is_empty() {
                        summary_parts.push(format!("扫描新增 {} 首", newly_added_ids.len()));
                    } else {
                        summary_parts.push(format!("扫描完成（共 {} 首，无新曲）", scan_res.total_found));
                    }
                }
            }

            // Step 2: Auto Scrape
            if auto.auto_scrape.enabled {
                let mut scrape_targets: Vec<String> = if auto.auto_scrape.scope == "new_only" {
                    newly_added_ids.clone()
                } else {
                    self.db
                        .list_tracks(&TrackListFilters::default())
                        .into_iter()
                        .filter(|t| {
                            t.status == "pending_scrape"
                                || (!auto.auto_scrape.skip_failed
                                    && t.status == "error"
                                    && t.scraped_meta.is_none())
                        })
                        .map(|t| t.id)
                        .collect()
                };

                if auto.auto_scrape.max_per_run > 0
                    && scrape_targets.len() > auto.auto_scrape.max_per_run as usize
                {
                    scrape_targets.truncate(auto.auto_scrape.max_per_run as usize);
                }

                if !scrape_targets.is_empty() {
                    scraped_target_ids = scrape_targets.clone();
                    let scrape_res =
                        scrape_batch_tracks(&self.db, &self.events, Some(scrape_targets)).await?;
                    summary_parts.push(format!(
                        "刮削成功 {}/{}",
                        scrape_res.succeeded, scrape_res.total
                    ));
                } else {
                    summary_parts.push("无需刮削".into());
                }
            }

            // Step 3: Auto Organize
            if auto.auto_organize.enabled {
                if settings.target_dir.trim().is_empty() {
                    summary_parts.push("跳过整理（未配置整理目录）".into());
                } else {
                    let mut session_ids: HashSet<String> = HashSet::new();
                    session_ids.extend(newly_added_ids.iter().cloned());
                    session_ids.extend(scraped_target_ids.iter().cloned());

                    let all_pending = self.db.list_tracks(&TrackListFilters {
                        status: Some("pending_organize".into()),
                        ..Default::default()
                    });
                    let pending_org: Vec<TrackRecord> = if auto.auto_organize.scope == "new_only" {
                        all_pending
                            .into_iter()
                            .filter(|t| session_ids.contains(&t.id))
                            .collect()
                    } else {
                        all_pending
                    };

                    let mut skipped_by_rule = 0usize;
                    let mut eligible = Vec::new();
                    for track in pending_org {
                        if get_track_score(&track) < auto.auto_organize.min_match_score {
                            skipped_by_rule += 1;
                            continue;
                        }
                        if auto.auto_organize.require_cover && !track_has_cover(&track) {
                            skipped_by_rule += 1;
                            continue;
                        }
                        if auto.auto_organize.require_lyrics && !track_has_lyrics(&track) {
                            skipped_by_rule += 1;
                            continue;
                        }
                        eligible.push(track.id);
                    }

                    if auto.auto_organize.max_per_run > 0
                        && eligible.len() > auto.auto_organize.max_per_run as usize
                    {
                        eligible.truncate(auto.auto_organize.max_per_run as usize);
                    }

                    if !eligible.is_empty() {
                        let org_res =
                            organize_batch_tracks(&self.db, &self.events, Some(eligible)).await?;
                        let skip_note = if skipped_by_rule > 0 {
                            format!("（{} 首未达自动整理条件跳过）", skipped_by_rule)
                        } else {
                            String::new()
                        };
                        summary_parts.push(format!(
                            "整理成功 {}/{}{}",
                            org_res.succeeded, org_res.total, skip_note
                        ));
                    } else if skipped_by_rule > 0 {
                        summary_parts.push(format!("整理跳过 {} 首（未达匹配分/条件）", skipped_by_rule));
                    } else {
                        summary_parts.push("无需整理".into());
                    }
                }
            }

            Ok(())
        }
        .await;

        let mut inner = self.inner.lock().unwrap();
        inner.last_run_at = Some(Utc::now().to_rfc3339());
        inner.last_result = Some(match run_result {
            Ok(()) => format!("{}：{}", reason, summary_parts.join(" · ")),
            Err(err) => format!("{}失败：{}", reason, err),
        });
        inner.running = false;
    }
}
