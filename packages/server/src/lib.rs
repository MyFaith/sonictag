pub mod ai;
pub mod ai_audit;
pub mod auth;
pub mod automation;
pub mod chinese;
pub mod cue;
pub mod db;
pub mod env_check;
pub mod events;
pub mod models;
pub mod organizer;
pub mod path_meta;
pub mod routes;
pub mod scanner;
pub mod scraper;
pub mod tagger;
pub mod template;
pub mod version;

use anyhow::Result;
use axum::Router;

use crate::automation::AutomationManager;
use crate::db::AppDatabase;
use crate::events::EventHub;
use crate::routes::{build_router, AppState};

pub fn create_app(db_path: Option<&str>, disable_auth: bool) -> Result<(Router, AppState)> {
    let db = AppDatabase::open(db_path)?;
    let events = EventHub::new();
    let automation = AutomationManager::new(db.clone(), events.clone());
    let state = AppState {
        db,
        events,
        automation,
        disable_auth,
    };
    let router = build_router(state.clone());
    Ok((router, state))
}
