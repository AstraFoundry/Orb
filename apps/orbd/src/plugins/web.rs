//! Web entries carry a per-file, per-generation signature. No daemon token
//! reaches HTML. MCP uses a separate credential per running plugin scope.
use super::*;
use axum::{
    Json, Router,
    extract::{DefaultBodyLimit, Path as Route, Query, State},
    http::{HeaderMap, StatusCode},
    response::{IntoResponse, Response},
    routing::{get, post},
};
use hmac::{Hmac, Mac};
use sha2::Sha256;
use subtle::ConstantTimeEq;

const CSP: &str = "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:; font-src data:; connect-src 'none'; frame-ancestors mygo://localhost";

pub(super) fn validate_entry(html: &str) -> Result<()> {
    crate::surface::html(html.as_bytes())
}

impl Plugins {
    fn sign(&self, rel: &str) -> String {
        let mut hmac =
            Hmac::<Sha256>::new_from_slice(&self.0.signing_key).expect("fixed-length key");
        hmac.update(rel.as_bytes());
        format!("{:x}", hmac.finalize().into_bytes())
    }

    pub(super) fn web_path(&self, id: &str, n: u64, file: &str) -> String {
        let path = format!("{id}/{n}/{file}");
        format!("/surface/plugin/{path}?sig={}", self.sign(&path))
    }

    pub fn router(&self, port: u16) -> Router {
        self.0.port.store(port, Ordering::Release);
        Router::new()
            .route("/surface/plugin/{id}/{n}/{*file}", get(entry))
            .route("/surface/plugin-mcp/{id}", post(mcp))
            .route("/plugin-mcp/{id}", post(mcp))
            .layer(DefaultBodyLimit::max(1 << 20))
            .with_state(self.clone())
    }

    pub fn mcp_servers(&self) -> Vec<Value> {
        let port = self.0.port.load(Ordering::Acquire);
        if port == 0 {
            return vec![];
        }
        self.0.db.read().active().into_iter().filter_map(|(id,record,_)|{
            let scope=record.scope.as_ref()?;
            if scope.tools.is_empty(){return None;}
            Some(json!({"type":"http","name":format!("orb-{id}"),"url":format!("http://127.0.0.1:{port}/surface/plugin-mcp/{id}"),
                "headers":[{"name":"Authorization","value":format!("Bearer {}",scope.token)}]}))
        }).collect()
    }
}

async fn entry(
    State(plugins): State<Plugins>,
    Route((id, n, file)): Route<(String, u64, String)>,
    Query(query): Query<HashMap<String, String>>,
) -> Response {
    let forbidden = || StatusCode::FORBIDDEN.into_response();
    let Some(signature) = query.get("sig") else {
        return forbidden();
    };
    let expected = plugins.sign(&format!("{id}/{n}/{file}"));
    if !bool::from(signature.as_bytes().ct_eq(expected.as_bytes())) {
        return forbidden();
    }
    let Ok(scope) = plugins.scope(&id) else {
        return forbidden();
    };
    if scope.n != n {
        return forbidden();
    }
    let Some(html) = scope.pkg.entries.get(&file) else {
        return forbidden();
    };
    (
        [
            ("Content-Security-Policy", CSP),
            ("Content-Type", "text/html; charset=utf-8"),
            ("X-Content-Type-Options", "nosniff"),
            ("Cache-Control", "no-store"),
        ],
        html.clone(),
    )
        .into_response()
}

async fn mcp(
    State(plugins): State<Plugins>,
    Route(id): Route<String>,
    headers: HeaderMap,
    Json(request): Json<Value>,
) -> Response {
    let forbidden = || StatusCode::FORBIDDEN.into_response();
    if headers.contains_key("Origin") {
        return forbidden();
    }
    let Ok(scope) = plugins.scope(&id) else {
        return forbidden();
    };
    let supplied = headers
        .get("Authorization")
        .and_then(|v| v.to_str().ok())
        .and_then(|v| v.strip_prefix("Bearer "))
        .unwrap_or("");
    if !bool::from(scope.token.as_bytes().ct_eq(supplied.as_bytes())) {
        return forbidden();
    }
    let result = match s(&request, "method") {
        "initialize" => Ok(
            json!({"protocolVersion":"2025-11-25","capabilities":{"tools":{}},"serverInfo":{"name":id,"version":"1"}}),
        ),
        "notifications/initialized" => return StatusCode::ACCEPTED.into_response(),
        "tools/list" => Ok(json!({"tools":scope.tools})),
        "tools/call" => {
            let params = &request["params"];
            scope
                .call(s(params, "name"), &params["arguments"])
                .await
                .map(|value| json!({"content":[{"type":"text","text":value.to_string()}]}))
        }
        _ => Err(anyhow::anyhow!("Unknown plugin method.")),
    };
    let mut message = json!({"jsonrpc":"2.0","id":request["id"]});
    match result {
        Ok(value) => message["result"] = value,
        Err(_) => message["error"] = json!({"code":-32000,"message":"Plugin request failed."}),
    }
    Json(message).into_response()
}
