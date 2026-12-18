use once_cell::sync::OnceCell;
use std::path::PathBuf;

static CACHED_VERSION: OnceCell<String> = OnceCell::new();

pub fn get_current_version() -> &'static str {
    CACHED_VERSION.get_or_init(|| {
        if let Ok(mut dir) = std::env::current_dir() {
            for _ in 0..6 {
                let pkg_path: PathBuf = dir.join("package.json");
                if pkg_path.exists() {
                    if let Ok(raw) = std::fs::read_to_string(&pkg_path) {
                        if let Ok(val) = serde_json::from_str::<serde_json::Value>(&raw) {
                            if val.get("name").and_then(|v| v.as_str()) == Some("sonictag") {
                                if let Some(ver) = val.get("version").and_then(|v| v.as_str()) {
                                    let trimmed = ver.trim();
                                    if !trimmed.is_empty() {
                                        return trimmed.to_string();
                                    }
                                }
                            }
                        }
                    }
                }
                if !dir.pop() {
                    break;
                }
            }
        }
        env!("CARGO_PKG_VERSION").to_string()
    })
}
