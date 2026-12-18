use chrono::Utc;
use std::collections::HashMap;
use std::sync::{Arc, RwLock};
use tokio::sync::broadcast;

use crate::models::{ActiveTaskState, TaskProgressEvent};

#[derive(Debug, Clone)]
pub enum SseMessage {
    Progress(TaskProgressEvent),
    ActiveTasks(Vec<ActiveTaskState>),
}

#[derive(Clone)]
pub struct EventHub {
    tx: broadcast::Sender<SseMessage>,
    active_tasks: Arc<RwLock<HashMap<String, ActiveTaskState>>>,
}

impl Default for EventHub {
    fn default() -> Self {
        Self::new()
    }
}

impl EventHub {
    pub fn new() -> Self {
        let (tx, _) = broadcast::channel(512);
        Self {
            tx,
            active_tasks: Arc::new(RwLock::new(HashMap::new())),
        }
    }

    pub fn subscribe(&self) -> broadcast::Receiver<SseMessage> {
        self.tx.subscribe()
    }

    pub fn emit_progress(&self, mut event: TaskProgressEvent) -> TaskProgressEvent {
        if event.timestamp.is_empty() {
            event.timestamp = Utc::now().to_rfc3339();
        }
        let _ = self.tx.send(SseMessage::Progress(event.clone()));
        event
    }

    pub fn list_active_tasks(&self) -> Vec<ActiveTaskState> {
        self.active_tasks
            .read()
            .map(|m| m.values().cloned().collect())
            .unwrap_or_default()
    }

    pub fn has_batch_task(&self, task_type: Option<&str>) -> bool {
        self.active_tasks
            .read()
            .map(|m| {
                m.values()
                    .any(|t| t.scope == "batch" && task_type.map_or(true, |ty| t.task_type == ty))
            })
            .unwrap_or(false)
    }

    pub fn is_track_busy(&self, track_id: &str) -> bool {
        self.active_tasks
            .read()
            .map(|m| m.values().any(|t| t.track_ids.iter().any(|id| id == track_id)))
            .unwrap_or(false)
    }

    pub fn start_task(
        &self,
        task_id: String,
        task_type: &str,
        scope: &str,
        track_ids: Vec<String>,
        current: usize,
        total: usize,
        message: String,
    ) -> ActiveTaskState {
        let state = ActiveTaskState {
            task_id: task_id.clone(),
            task_type: task_type.to_string(),
            scope: scope.to_string(),
            track_ids,
            current,
            total,
            message,
            started_at: Utc::now().to_rfc3339(),
        };
        if let Ok(mut map) = self.active_tasks.write() {
            map.insert(task_id, state.clone());
        }
        let _ = self.tx.send(SseMessage::ActiveTasks(self.list_active_tasks()));
        state
    }

    pub fn update_task(&self, task_id: &str, current: usize, total: usize, message: String) {
        let mut changed = false;
        if let Ok(mut map) = self.active_tasks.write() {
            if let Some(existing) = map.get_mut(task_id) {
                existing.current = current;
                existing.total = total;
                existing.message = message;
                changed = true;
            }
        }
        if changed {
            let _ = self.tx.send(SseMessage::ActiveTasks(self.list_active_tasks()));
        }
    }

    pub fn finish_task(&self, task_id: &str) {
        let removed = self
            .active_tasks
            .write()
            .map(|mut map| map.remove(task_id).is_some())
            .unwrap_or(false);
        if removed {
            let _ = self.tx.send(SseMessage::ActiveTasks(self.list_active_tasks()));
        }
    }
}
