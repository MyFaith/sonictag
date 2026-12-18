use axum::http::{header, HeaderMap, HeaderValue};
use chrono::{Duration, Utc};
use once_cell::sync::Lazy;
use rand::RngCore;
use scrypt::{scrypt, Params};
use sha2::{Digest, Sha256};
use std::collections::HashMap;
use std::sync::Mutex;
use std::time::{Duration as StdDuration, Instant};

use crate::db::AppDatabase;
use crate::models::AuthStatus;

pub const SESSION_COOKIE_NAME: &str = "sonictag_session";
const SESSION_TTL_SECONDS: i64 = 30 * 24 * 60 * 60;
const MIN_PASSWORD_LENGTH: usize = 6;
const MAX_PASSWORD_LENGTH: usize = 128;

const LOGIN_WINDOW: StdDuration = StdDuration::from_secs(15 * 60);
const MAX_LOGIN_FAILURES: u32 = 10;

struct FailureRecord {
    count: u32,
    reset_at: Instant,
}

static LOGIN_FAILURES: Lazy<Mutex<HashMap<String, FailureRecord>>> =
    Lazy::new(|| Mutex::new(HashMap::new()));

pub fn validate_password_strength(password: &str) -> Option<String> {
    let len = password.chars().count();
    if len < MIN_PASSWORD_LENGTH {
        return Some(format!("密码长度不能少于 {} 位", MIN_PASSWORD_LENGTH));
    }
    if len > MAX_PASSWORD_LENGTH {
        return Some(format!("密码长度不能超过 {} 位", MAX_PASSWORD_LENGTH));
    }
    None
}

pub fn hash_password(password: &str, salt: Option<&str>) -> (String, String) {
    let actual_salt = match salt {
        Some(s) => s.to_string(),
        None => {
            let mut bytes = [0u8; 16];
            rand::thread_rng().fill_bytes(&mut bytes);
            hex::encode(bytes)
        }
    };
    let params = Params::new(14, 8, 1, 64).expect("valid scrypt params");
    let mut output = [0u8; 64];
    scrypt(password.as_bytes(), actual_salt.as_bytes(), &params, &mut output)
        .expect("scrypt derivation");
    (hex::encode(output), actual_salt)
}

pub fn verify_password(password: &str, expected_hash: &str, salt: &str) -> bool {
    let Ok(expected) = hex::decode(expected_hash) else {
        return false;
    };
    let params = Params::new(14, 8, 1, 64).expect("valid scrypt params");
    let mut derived = [0u8; 64];
    if scrypt(password.as_bytes(), salt.as_bytes(), &params, &mut derived).is_err() {
        return false;
    }
    if derived.len() != expected.len() {
        return false;
    }
    let mut diff = 0u8;
    for (a, b) in derived.iter().zip(expected.iter()) {
        diff |= a ^ b;
    }
    diff == 0
}

pub fn hash_session_token(raw_token: &str) -> String {
    let mut hasher = Sha256::new();
    hasher.update(raw_token.as_bytes());
    hex::encode(hasher.finalize())
}

pub fn parse_session_cookie(headers: &HeaderMap) -> Option<String> {
    let cookie_header = headers.get(header::COOKIE)?.to_str().ok()?;
    for part in cookie_header.split(';') {
        if let Some((k, v)) = part.split_once('=') {
            if k.trim() == SESSION_COOKIE_NAME {
                let raw = v.trim();
                return urlencoding::decode(raw)
                    .map(|c| c.into_owned())
                    .ok()
                    .or_else(|| Some(raw.to_string()));
            }
        }
    }
    None
}

fn is_secure_request(headers: &HeaderMap) -> bool {
    if let Some(proto) = headers.get("x-forwarded-proto").and_then(|v| v.to_str().ok()) {
        if proto.split(',').next().map(str::trim) == Some("https") {
            return true;
        }
    }
    false
}

pub fn issue_session_cookie(db: &AppDatabase, req_headers: &HeaderMap) -> HeaderValue {
    let mut raw_bytes = [0u8; 32];
    rand::thread_rng().fill_bytes(&mut raw_bytes);
    let raw_token = hex::encode(raw_bytes);
    let token_hash = hash_session_token(&raw_token);
    let expires_at = (Utc::now() + Duration::seconds(SESSION_TTL_SECONDS)).to_rfc3339();
    db.create_auth_session(&token_hash, &expires_at);

    let mut attrs = vec![
        format!("{}={}", SESSION_COOKIE_NAME, urlencoding::encode(&raw_token)),
        "Path=/".to_string(),
        "HttpOnly".to_string(),
        "SameSite=Lax".to_string(),
        format!("Max-Age={}", SESSION_TTL_SECONDS),
    ];
    if is_secure_request(req_headers) {
        attrs.push("Secure".to_string());
    }
    HeaderValue::from_str(&attrs.join("; ")).unwrap()
}

pub fn clear_session_cookie(db: &AppDatabase, req_headers: &HeaderMap) -> HeaderValue {
    if let Some(raw_token) = parse_session_cookie(req_headers) {
        db.delete_auth_session(&hash_session_token(&raw_token));
    }
    let mut attrs = vec![
        format!("{}=", SESSION_COOKIE_NAME),
        "Path=/".to_string(),
        "HttpOnly".to_string(),
        "SameSite=Lax".to_string(),
        "Max-Age=0".to_string(),
    ];
    if is_secure_request(req_headers) {
        attrs.push("Secure".to_string());
    }
    HeaderValue::from_str(&attrs.join("; ")).unwrap()
}

pub fn is_request_authenticated(db: &AppDatabase, headers: &HeaderMap) -> bool {
    if db.get_auth_config().is_none() {
        return false;
    }
    let Some(raw_token) = parse_session_cookie(headers) else {
        return false;
    };
    db.has_valid_auth_session(&hash_session_token(&raw_token))
}

pub fn get_auth_status(db: &AppDatabase, headers: &HeaderMap) -> AuthStatus {
    match db.get_auth_config() {
        None => AuthStatus {
            needs_password_setup: true,
            authenticated: false,
            password_updated_at: None,
        },
        Some(cfg) => AuthStatus {
            needs_password_setup: false,
            authenticated: is_request_authenticated(db, headers),
            password_updated_at: Some(cfg.updated_at),
        },
    }
}

pub fn check_login_rate_limit(ip: &str) -> Result<(), u64> {
    let now = Instant::now();
    let map = LOGIN_FAILURES.lock().unwrap();
    if let Some(entry) = map.get(ip) {
        if now < entry.reset_at && entry.count >= MAX_LOGIN_FAILURES {
            let secs = entry.reset_at.saturating_duration_since(now).as_secs().max(1);
            return Err(secs);
        }
    }
    Ok(())
}

pub fn record_login_failure(ip: &str) {
    let now = Instant::now();
    let mut map = LOGIN_FAILURES.lock().unwrap();
    match map.get_mut(ip) {
        Some(entry) if now < entry.reset_at => {
            entry.count += 1;
        }
        _ => {
            map.insert(
                ip.to_string(),
                FailureRecord {
                    count: 1,
                    reset_at: now + LOGIN_WINDOW,
                },
            );
        }
    }
}

pub fn clear_login_failures(ip: &str) {
    let mut map = LOGIN_FAILURES.lock().unwrap();
    map.remove(ip);
}
