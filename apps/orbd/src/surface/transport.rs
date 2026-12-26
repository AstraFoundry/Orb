use super::*;
use axum::{
    Json, Router,
    body::{Body, to_bytes},
    extract::{
        FromRequestParts, Request, State, WebSocketUpgrade,
        ws::{Message, WebSocket},
    },
    http::{HeaderMap, HeaderValue, Method, StatusCode, header},
    response::{IntoResponse, Response},
    routing::any,
};
use interactions::Reply;
use subtle::ConstantTimeEq;
use tokio::sync::watch;
use tokio_util::sync::CancellationToken;

pub(super) const MAX_REQUEST: usize = (2 << 20) + (64 << 10);
const CSP: &str = "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src 'self' data:; sandbox allow-scripts; base-uri 'none'; form-action 'none'";
#[derive(Clone)]
struct Server {
    store: Store,
    token: Arc<str>,
    changes: watch::Sender<u64>,
    shutdown: CancellationToken,
    pages: reader::Pages,
}
pub fn router(
    store: Store,
    _dir: std::path::PathBuf,
    token: String,
    changes: watch::Sender<u64>,
    shutdown: CancellationToken,
) -> Router {
    Router::new()
        .route("/surface/", any(handler))
        .route("/surface/{*path}", any(handler))
        .with_state(Server {
            store,
            token: token.into(),
            changes,
            shutdown,
            pages: Default::default(),
        })
}
pub(super) fn unquote(raw: &str) -> Result<String> {
    Ok(percent_encoding::percent_decode_str(raw)
        .decode_utf8()
        .map_err(|_| Invalid)?
        .into_owned())
}
pub(super) fn authorized(headers: &HeaderMap, query: &str, token: &str) -> bool {
    if token.is_empty()
        || headers.get_all(header::AUTHORIZATION).iter().count() > 1
        || headers.get_all("x-orb-token").iter().count() > 1
    {
        return false;
    }
    let matches = |x: &str| bool::from(x.as_bytes().ct_eq(token.as_bytes()));
    if let Some(a) = headers.get(header::AUTHORIZATION) {
        return a
            .to_str()
            .ok()
            .and_then(|a| a.split_once(' '))
            .is_some_and(|(scheme, value)| {
                scheme.eq_ignore_ascii_case("Bearer") && matches(value)
            });
    }
    if let Some(x) = headers.get("x-orb-token") {
        return x.to_str().is_ok_and(matches);
    }
    let mut params = query
        .split('&')
        .filter_map(|p| p.split_once('='))
        .filter(|(k, _)| unquote(k).is_ok_and(|key| key == "token"));
    params
        .next()
        .is_some_and(|(_, v)| unquote(&v.replace('+', " ")).is_ok_and(|x| matches(&x)))
        && params.next().is_none()
}
fn origin(headers: &HeaderMap) -> bool {
    let Some(value) = headers.get(header::ORIGIN) else {
        return true;
    };
    if headers.get_all(header::ORIGIN).iter().count() != 1 {
        return false;
    }
    headers
        .get(header::HOST)
        .and_then(|h| h.to_str().ok())
        .is_some_and(|host| {
            value
                .as_bytes()
                .eq_ignore_ascii_case(format!("http://{host}").as_bytes())
        })
}
pub(super) fn sandbox_key(token: &str, path: &str) -> String {
    use hmac::{Hmac, Mac};
    let mut mac = Hmac::<sha2::Sha256>::new_from_slice(token.as_bytes())
        .expect("HMAC accepts arbitrary key length");
    mac.update(b"orb-sandbox-v1:");
    mac.update(path.as_bytes());
    hex(&mac.finalize().into_bytes())
}
fn error(e: anyhow::Error) -> Response {
    match e.downcast_ref::<Problem>() {
        Some(Missing) => (StatusCode::NOT_FOUND, "Surface or asset not found").into_response(),
        Some(Invalid) => (StatusCode::BAD_REQUEST, "Invalid surface").into_response(),
        Some(Conflict) => (StatusCode::CONFLICT, "Surface conflict").into_response(),
        None => (
            StatusCode::INTERNAL_SERVER_ERROR,
            "Surface operation failed",
        )
            .into_response(),
    }
}
async fn handler(State(server): State<Server>, req: Request) -> Response {
    let asset = req.uri().path().starts_with("/surface/assets/")
        || req.uri().path().starts_with("/surface/sandbox/");
    let mut response = serve(server, req).await.unwrap_or_else(error);
    let h = response.headers_mut();
    h.insert(header::CACHE_CONTROL, HeaderValue::from_static("no-store"));
    h.insert(
        header::REFERRER_POLICY,
        HeaderValue::from_static("no-referrer"),
    );
    h.insert(
        header::X_CONTENT_TYPE_OPTIONS,
        HeaderValue::from_static("nosniff"),
    );
    if asset {
        h.insert(
            header::CONTENT_SECURITY_POLICY,
            HeaderValue::from_static(CSP),
        );
    }
    response
}
type Query = HashMap<String, String>;
async fn serve(server: Server, req: Request) -> Result<Response> {
    let (mut parts, body) = req.into_parts();
    let path = parts.uri.path();
    let query = parts.uri.query().unwrap_or("");
    let write = parts.method != Method::GET;
    let sandbox = !server.token.is_empty()
        && !write
        && path.starts_with("/surface/sandbox/")
        && authorized(&parts.headers, query, &sandbox_key(&server.token, path));
    if !sandbox && !authorized(&parts.headers, query, &server.token) {
        return Ok((
            StatusCode::UNAUTHORIZED,
            [(header::WWW_AUTHENTICATE, "Bearer")],
            "Unauthorized",
        )
            .into_response());
    }
    if (write || path == "/surface/ws") && !origin(&parts.headers) {
        return Ok(StatusCode::FORBIDDEN.into_response());
    }
    let mut q = Query::new();
    for raw in query.split('&') {
        if let Some((k, v)) = raw.split_once('=') {
            q.entry(unquote(k)?)
                .or_insert(unquote(&v.replace('+', " "))?);
        }
    }
    let route = path
        .strip_prefix("/surface/")
        .ok_or(Missing)?
        .split('/')
        .map(unquote)
        .collect::<Result<Vec<_>>>()?;
    let refs = route.iter().map(String::as_str).collect::<Vec<_>>();
    let method = match refs.as_slice() {
        ["feed", "preferences"] | ["posts", _, "vote"] => "PUT",
        ["feed", "receipts"]
        | ["goals", _, "commands"]
        | ["goals", _, "board", "changes"]
        | [
            "goals" | "posts" | "feed",
            _,
            "archive" | "unarchive" | "restore" | "reviews" | "comments",
        ]
        | ["goals" | "posts" | "feed", _, "answers", _] => "POST",
        ["goals" | "posts" | "feed", _] if parts.method == Method::DELETE => "DELETE",
        _ => "GET",
    };
    if parts.method.as_str() != method {
        return Ok((StatusCode::METHOD_NOT_ALLOWED, [(header::ALLOW, method)]).into_response());
    }
    if refs == ["ws"] {
        let scope = q.remove("scope").unwrap_or_default();
        let upgrade = WebSocketUpgrade::from_request_parts(&mut parts, &())
            .await
            .map_err(|_| Invalid)?;
        return Ok(upgrade
            .max_message_size(65536)
            .on_upgrade(move |ws| socket(ws, scope, server)));
    }
    let is_asset = matches!(refs.first(), Some(&"assets" | &"sandbox"));
    let body = if write {
        tokio::time::timeout(
            std::time::Duration::from_secs(15),
            to_bytes(body, MAX_REQUEST),
        )
        .await
        .map_err(|_| Invalid)?
        .map_err(|_| Invalid)?
    } else {
        Default::default()
    };
    let store = server.store.clone();
    let result = tokio::task::spawn_blocking(move || {
        let route = route.iter().map(String::as_str).collect::<Vec<_>>();
        if is_asset {
            return store
                .with(|db| asset(&store, db, &route))
                .map(Output::Asset);
        }
        store
            .surface(|v| v.route(&route, method, &q, &body, &server.pages))
            .map(Output::Data)
    })
    .await??;
    match result {
        Output::Asset((mime, bytes)) => {
            Ok(([(header::CONTENT_TYPE, mime)], Body::from(bytes)).into_response())
        }
        Output::Data(reply) => {
            if write && reply.status < 300 {
                server.changes.send_modify(|n| *n = n.wrapping_add(1));
            }
            let reply = interactions::dispatch(server.store, reply).await?;
            Ok((StatusCode::from_u16(reply.status)?, Json(reply.value)).into_response())
        }
    }
}
enum Output {
    Asset((&'static str, Vec<u8>)),
    Data(Reply),
}
fn kind(name: &str) -> Result<&'static str> {
    match name {
        "goals" | "goal" => Ok("goal"),
        "feed" | "posts" | "post" => Ok("post"),
        _ => bail!(Missing),
    }
}
impl View<'_> {
    fn route(
        &mut self,
        path: &[&str],
        method: &str,
        q: &Query,
        body: &[u8],
        pages: &reader::Pages,
    ) -> Result<Reply> {
        let get = |k: &str| q.get(k).map_or("", String::as_str);
        let mut value = match path {
            ["capabilities"] => json!({"boards":1,"reader":1,"readerInstructions":1,"actions":1}),
            ["projects"] => self.projects()?,
            ["results"] => self.result(get("goal"), get("receipt"))?,
            ["actions"] => self.actions()?,
            ["feed", "unread" | "stories" | "preferences" | "receipts"] | ["posts", _, "vote"] => {
                return self.reader(path, q, body, pages);
            }
            ["goals", id, "board"] => {
                let d = self.detail("goal", id, false)?;
                if get("revision").is_empty() {
                    d["board"].clone()
                } else {
                    let rev: i64 = get("revision").parse().map_err(|_| Invalid)?;
                    ensure!(rev > 0, Invalid);
                    board::read(self.db, id, rev)?
                }
            }
            ["goals", id, "commands"] | ["goals", id, "board", "changes"] => {
                let d = self.detail("goal", id, false)?;
                match self.change(&d, decode(body)?) {
                    Err(e) if matches!(e.downcast_ref::<Problem>(), Some(Conflict)) => {
                        return Ok(Reply::conflict(d["board"].clone()));
                    }
                    r => r?,
                }
            }
            [name @ ("goals" | "posts" | "feed"), rest @ ..] => {
                let k = kind(name)?;
                match rest {
                    [] => json!(
                        self.details(k, get("archived") == "1")?
                            .iter()
                            .map(summary)
                            .collect::<Vec<_>>()
                    ),
                    [id] if method == "DELETE" => self.mark(k, id, "delete")?,
                    [id] => self.detail(k, id, true)?,
                    [id, op @ ("restore" | "archive" | "unarchive")] => self.mark(k, id, op)?,
                    [id, op @ ("comments" | "reviews")] => {
                        return self.human(k, id, body, *op == "reviews");
                    }
                    [id, "answers", ask] => return self.answer(k, id, ask, body),
                    _ => bail!(Missing),
                }
            }
            _ => bail!(Missing),
        };
        if get("compact") == "1" && value.is_object() {
            compact(&mut value);
        }
        Ok(Reply::ok(value))
    }
}
pub(crate) fn html(bytes: &[u8]) -> Result<()> {
    // Same defense-in-depth checks as core/surface/dynamic.go. Browser CSP
    // and path-bound iframe credentials enforce the separate trust boundary.
    static RULES: std::sync::LazyLock<regex::RegexSet> = std::sync::LazyLock::new(|| {
        regex::RegexSet::new([
        r#"(?is)<script\b(?:[^>"']|"[^"]*"|'[^']*')*?[\s/]src\s*[=/>]"#,
        r#"(?i)\bhttps?\s*:[\s\\/]*[/\\]|(?:href|src|srcset|action)\s*=\s*["']?\s*//|(?:url|fetch)\(\s*["'\x60]?\s*//"#,
        r#"(?is)\b(?:localStorage|sessionStorage)\b|\bdocument\s*(?:\.\s*cookie\b|\[\s*["']cookie["']\s*\])"#,
        r"(?is)<(?:base|iframe|frame|object|embed)\b|<meta\b[^>]*\bhttp-equiv\b"
    ]).expect("surface HTML guard rules")
    });
    let text = std::str::from_utf8(bytes).map_err(|_| Invalid)?;
    ensure!(
        !text.is_empty()
            && !RULES.is_match(&html_escape::decode_html_entities(text).replace('\0', "")),
        Invalid
    );
    Ok(())
}
fn asset(store: &Store, db: &Connection, route: &[&str]) -> Result<(&'static str, Vec<u8>)> {
    let [scope, name, id, path @ ..] = route else {
        bail!(Missing)
    };
    let k = kind(name)?;
    let ext = path
        .last()
        .ok_or(Missing)?
        .rsplit('.')
        .next()
        .unwrap_or("")
        .to_ascii_lowercase();
    let dynamic = matches!(ext.as_str(), "html" | "htm");
    ensure!(*scope != "sandbox" || dynamic, Missing);
    let dir = Dir::target(store, k, id, false)?;
    if k == "post" {
        reader::check(db, id)?
    } else {
        goals::load(&dir)?;
    }
    let bytes = dir.asset(path)?;
    let mime = if dynamic {
        html(&bytes)?;
        "text/html; charset=utf-8"
    } else if matches!(
        ext.as_str(),
        "png" | "gif" | "jpg" | "jpeg" | "webp" | "avif"
    ) {
        if bytes.starts_with(b"\x89PNG\r\n\x1a\n") {
            "image/png"
        } else if bytes.starts_with(b"GIF87a") || bytes.starts_with(b"GIF89a") {
            "image/gif"
        } else if bytes.starts_with(b"\xff\xd8\xff") {
            "image/jpeg"
        } else if bytes.starts_with(b"RIFF") && bytes.get(8..12) == Some(b"WEBP") {
            "image/webp"
        } else if bytes.get(4..12) == Some(b"ftypavif") {
            "image/avif"
        } else {
            "application/octet-stream"
        }
    } else {
        "application/octet-stream"
    };
    Ok((mime, bytes))
}
async fn socket(mut ws: WebSocket, scope: String, server: Server) {
    let mut updates = server.store.updates.subscribe();
    loop {
        tokio::select! {
            _=server.shutdown.cancelled()=>break,
            message=ws.recv()=>if !matches!(message,Some(Ok(Message::Ping(_)|Message::Pong(_)))){break},
            event=updates.recv()=>{
                let Ok(v)=event else{break};
                let story=v["kind"]=="post"&&s(&v,"id").starts_with("story-");
                let allowed=match scope.as_str(){
                    "goals"=>v["kind"]=="goal",
                    "feed"=>(story||v["id"]=="preferences")&&!matches!(s(&v,"type"),"document"|"asset"),
                    "actions"=>!story&&matches!(s(&v,"type"),"action.updated"|"comment"|"answer"|"state"|"document"),
                    _=>true
                };
                if !allowed{continue}
                if !matches!(tokio::time::timeout(std::time::Duration::from_secs(5),ws.send(Message::Text(v.to_string().into()))).await,Ok(Ok(()))){break}
            }
        }
    }
}
