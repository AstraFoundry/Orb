//! Explicit ChatGPT sign-in and token rotation. Wire format and Keychain
//! account follow infrastructure/{brain/chatgpt,llm/codex}.go, ported from
//! AstraFoundry Arion. Never read another application's credentials.
use super::catalog::secret;
use anyhow::{Context, Result, anyhow, bail, ensure};
use axum::{
    Router,
    extract::{RawQuery, State},
    http::{HeaderMap, Method, StatusCode, header},
    response::{IntoResponse, Response},
    routing::get,
};
use base64::{Engine, engine::general_purpose::URL_SAFE_NO_PAD};
use reqwest::{Client, Url};
use serde::{Deserialize, Serialize, de::DeserializeOwned};
use serde_json::Value;
use sha2::{Digest, Sha256};
use std::{future::IntoFuture, process::Stdio, sync::Arc, time::Duration};
use subtle::ConstantTimeEq;
use tokio::{
    net::TcpListener,
    sync::{Mutex, oneshot},
    time::timeout,
};
use tokio_util::sync::CancellationToken;

const ISSUER: &str = "https://auth.openai.com";
const API: &str = "https://chatgpt.com/backend-api/codex";
const CLIENT_ID: &str = "app_EMoamEEZ73f0CkXaXp7hrann";
const ACCOUNT: &str = "brain/chatgpt";
const CALLBACK: &str = "/auth/callback";
const PORT: u16 = 1455;
const REJECTED: &str = "ChatGPT sign-in could not be completed.";
const CONNECTION: &str = "ChatGPT could not be reached.";
const RECONNECT: &str = "Please sign in to ChatGPT again.";
const SIGN_IN_TIMEOUT: &str = "ChatGPT sign-in timed out. Try again.";
const RETURN_PAGE: &str = r#"<!doctype html><html lang="en"><meta charset="utf-8"><title>Orb</title>
<body><main><h1>Return to Orb</h1><p>You can close this tab. Check Orb for your sign-in result.</p></main></body></html>"#;

// Rotating refresh tokens must be read, exchanged and saved in order, even
// when voice and the planner both ask for a model at the same time.
static ROTATION: Mutex<()> = Mutex::const_new(());

#[derive(Serialize, Deserialize)]
struct Credential {
    refresh_token: String,
    account_id: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    email: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    issuer: String,
}

// Deliberately not serializable or Debug. Only Credential goes to Keychain.
#[derive(Deserialize)]
struct Tokens {
    access_token: String,
    #[serde(default)]
    refresh_token: String,
    #[serde(default)]
    id_token: String,
}

fn valid_value(text: &str) -> bool {
    !text.trim().is_empty() && !text.chars().any(char::is_control)
}

impl Credential {
    fn parse(raw: &str) -> Result<Self> {
        let c: Self = serde_json::from_str(raw).map_err(|_| anyhow!(RECONNECT))?;
        ensure!(
            valid_value(&c.refresh_token) && valid_value(&c.account_id),
            RECONNECT
        );
        // A keychain value cannot choose where Orb sends the refresh token.
        ensure!(c.issuer.is_empty() || c.issuer == ISSUER, RECONNECT);
        Ok(c)
    }

    fn from_sign_in(tokens: &Tokens) -> Result<Self> {
        ensure!(valid_value(&tokens.refresh_token), REJECTED);
        let (account_id, email) = tokens.identity();
        ensure!(
            valid_value(&account_id),
            "No ChatGPT subscription account was returned."
        );
        Ok(Self {
            account_id,
            email,
            refresh_token: tokens.refresh_token.clone(),
            issuer: String::new(),
        })
    }

    fn save(&self) -> Result<()> {
        let json = serde_json::to_string(self).map_err(|_| anyhow!(REJECTED))?;
        secret(ACCOUNT, Some(&json))
            .map_err(|_| anyhow!("ChatGPT could not be saved in Keychain."))?;
        Ok(())
    }
}

impl Tokens {
    fn identity(&self) -> (String, String) {
        let (mut account, mut email) = (String::new(), String::new());
        // Parse metadata only from the trusted token endpoint's response.
        // These claims are never evidence of permission to use an account.
        for jwt in [&self.id_token, &self.access_token] {
            let mut parts = jwt.split('.');
            let (Some(_), Some(payload), Some(_), None) =
                (parts.next(), parts.next(), parts.next(), parts.next())
            else {
                continue;
            };
            let Ok(decoded) = URL_SAFE_NO_PAD.decode(payload.trim_end_matches('=')) else {
                continue;
            };
            let Ok(claims) = serde_json::from_slice::<Value>(&decoded) else {
                continue;
            };
            if account.is_empty() {
                account = claims["https://api.openai.com/auth"]["chatgpt_account_id"]
                    .as_str()
                    .unwrap_or_default()
                    .to_owned();
            }
            if email.is_empty() {
                email = claims["email"].as_str().unwrap_or_default().to_owned();
            }
        }
        (account, email)
    }
}

fn nonce() -> Result<String> {
    let mut bytes = [0u8; 32];
    getrandom::fill(&mut bytes).map_err(|_| anyhow!(REJECTED))?;
    Ok(URL_SAFE_NO_PAD.encode(bytes))
}

#[derive(Clone)]
struct Callback {
    state: String,
    host: String,
    // The sender is consumed only by a state-matching, unambiguous callback.
    tx: Arc<parking_lot::Mutex<Option<oneshot::Sender<Option<String>>>>>,
}

async fn redirect(
    State(cb): State<Callback>,
    method: Method,
    headers: HeaderMap,
    RawQuery(query): RawQuery,
) -> Response {
    let unexpected = || {
        (
            StatusCode::BAD_REQUEST,
            [(header::CACHE_CONTROL, "no-store")],
        )
            .into_response()
    };
    if method != Method::GET
        || headers
            .get(header::HOST)
            .is_none_or(|v| v.as_bytes() != cb.host.as_bytes())
    {
        return unexpected();
    }
    let Some(query) = query else {
        return unexpected();
    };
    if query.len() > 16_384 {
        return unexpected();
    }
    let mut url = Url::parse("http://localhost").expect("literal URL");
    url.set_query(Some(&query));
    let mut state = None;
    let mut code = None;
    let mut denied = false;
    for (key, value) in url.query_pairs() {
        match key.as_ref() {
            "state" if state.is_none() => state = Some(value),
            "code" if code.is_none() => code = Some(value),
            "error" => denied = true,
            "state" | "code" => return unexpected(),
            _ => {}
        }
    }
    if !state.is_some_and(|v| bool::from(v.as_bytes().ct_eq(cb.state.as_bytes()))) {
        return unexpected();
    }
    let Some(tx) = cb.tx.lock().take() else {
        return unexpected();
    };
    let code = code
        .filter(|x| !denied && valid_value(x))
        .map(|v| v.into_owned());
    let _ = tx.send(code);
    (
        [
            ("Cache-Control", "no-store"),
            ("Content-Type", "text/html; charset=utf-8"),
            ("Referrer-Policy", "no-referrer"),
            ("X-Content-Type-Options", "nosniff"),
            (
                "Content-Security-Policy",
                "default-src 'none'; form-action 'none'; base-uri 'none'",
            ),
        ],
        RETURN_PAGE,
    )
        .into_response()
}

struct Provider<'a> {
    issuer: &'a str,
    api: &'a str,
    client: Client,
}

fn client() -> Result<Client> {
    Client::builder()
        .timeout(Duration::from_secs(30))
        .redirect(reqwest::redirect::Policy::none())
        .build()
        .map_err(|_| anyhow!(CONNECTION))
}

impl Provider<'static> {
    fn production() -> Result<Self> {
        Ok(Self {
            issuer: ISSUER,
            api: API,
            client: client()?,
        })
    }
}

impl Provider<'_> {
    fn authorize(&self, redirect: &str, state: &str, verifier: &str) -> Result<Url> {
        let mut url = Url::parse(&format!("{}/oauth/authorize", self.issuer))?;
        let challenge = URL_SAFE_NO_PAD.encode(Sha256::digest(verifier.as_bytes()));
        url.query_pairs_mut().extend_pairs([
            ("response_type", "code"),
            ("client_id", CLIENT_ID),
            ("redirect_uri", redirect),
            ("scope", "openid profile email offline_access"),
            ("code_challenge", &challenge),
            ("code_challenge_method", "S256"),
            ("id_token_add_organizations", "true"),
            ("codex_cli_simplified_flow", "true"),
            ("state", state),
            ("originator", "orb"),
        ]);
        Ok(url)
    }

    async fn authorize_code<F, Fut>(&self, port: u16, browser: F) -> Result<Tokens>
    where
        F: FnOnce(Url) -> Fut,
        Fut: Future<Output = Result<()>>,
    {
        let verifier = nonce()?;
        let state = nonce()?;
        let listener = TcpListener::bind(("127.0.0.1", port)).await.map_err(|_| {
            anyhow!("Port 1455 is busy. Close other Codex/ChatGPT sign-in windows and try again.")
        })?;
        // Codex registers localhost:1455, while tests use an ephemeral port.
        let host = if port == PORT {
            format!("localhost:{PORT}")
        } else {
            listener.local_addr()?.to_string()
        };
        let redirect_uri = format!("http://{host}{CALLBACK}");
        let target = self.authorize(&redirect_uri, &state, &verifier)?;
        let (tx, rx) = oneshot::channel();
        let route = Router::new()
            .route(CALLBACK, get(redirect))
            .with_state(Callback {
                state,
                host,
                tx: Arc::new(parking_lot::Mutex::new(Some(tx))),
            });
        let shutdown = CancellationToken::new();
        let guard = shutdown.clone().drop_guard();
        let serving = axum::serve(listener, route)
            .with_graceful_shutdown(shutdown.cancelled_owned())
            .into_future();
        tokio::pin!(serving);
        let result = tokio::select! {
            _=&mut serving => bail!(REJECTED),
            result=async {
                browser(target).await.map_err(|_|anyhow!("Orb could not open your browser to sign in."))?;
                rx.await.ok().flatten().context(REJECTED)
            } => result
        };
        drop(guard);
        // Finish delivering the browser's page before retiring the listener.
        let _ = timeout(Duration::from_secs(2), serving).await;
        let code = result?;
        self.exchange(&[
            ("grant_type", "authorization_code"),
            ("client_id", CLIENT_ID),
            ("redirect_uri", &redirect_uri),
            ("code", &code),
            ("code_verifier", &verifier),
        ])
        .await
    }

    async fn exchange(&self, params: &[(&str, &str)]) -> Result<Tokens> {
        let req = self
            .client
            .post(format!("{}/oauth/token", self.issuer))
            .header(header::ACCEPT, "application/json")
            .form(params);
        let tokens: Tokens = receive(req).await?;
        ensure!(valid_value(&tokens.access_token), REJECTED);
        Ok(tokens)
    }

    async fn refresh(&self, mut c: Credential) -> Result<(Credential, String)> {
        let tokens = self
            .exchange(&[
                ("grant_type", "refresh_token"),
                ("client_id", CLIENT_ID),
                ("refresh_token", &c.refresh_token),
            ])
            .await?;
        let (account, email) = tokens.identity();
        ensure!(account.is_empty() || account == c.account_id, RECONNECT);
        if !tokens.refresh_token.is_empty() {
            ensure!(valid_value(&tokens.refresh_token), RECONNECT);
            c.refresh_token = tokens.refresh_token;
        }
        if !email.is_empty() {
            c.email = email;
        }
        Ok((c, tokens.access_token))
    }

    async fn models(&self, account: &str, access: &str) -> Result<Vec<String>> {
        let req = self
            .client
            .get(format!("{}/models?client_version=1.0.0", self.api))
            .header("originator", "orb")
            .header("ChatGPT-Account-ID", account)
            .bearer_auth(access);
        let list: Value = receive(req).await?;
        let mut models = vec![];
        for model in list["models"].as_array().context(REJECTED)? {
            let Some(id) = model["slug"].as_str() else {
                continue;
            };
            if model["visibility"] != "hide" && valid_value(id) && !models.iter().any(|v| v == id) {
                models.push(id.to_owned());
            }
        }
        ensure!(
            !models.is_empty(),
            "No ChatGPT models are available on this account."
        );
        Ok(models)
    }
}

// No provider bodies, bearer headers or user data in surfaced errors.
async fn receive<T: DeserializeOwned>(request: reqwest::RequestBuilder) -> Result<T> {
    let mut resp = request.send().await.map_err(|_| anyhow!(CONNECTION))?;
    if matches!(resp.status().as_u16(), 400 | 401 | 403) {
        bail!(REJECTED);
    }
    ensure!(resp.status().is_success(), CONNECTION);
    let mut bytes = vec![];
    while let Some(chunk) = resp.chunk().await.map_err(|_| anyhow!(CONNECTION))? {
        ensure!(bytes.len() + chunk.len() <= 4 << 20, REJECTED);
        bytes.extend_from_slice(&chunk);
    }
    serde_json::from_slice(&bytes).map_err(|_| anyhow!(REJECTED))
}

async fn open_browser(url: Url) -> Result<()> {
    let opened = tokio::process::Command::new("/usr/bin/open")
        .arg(url.as_str())
        .stdin(Stdio::null())
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .kill_on_drop(true)
        .status()
        .await?;
    ensure!(opened.success(), REJECTED);
    Ok(())
}

/// Called only by an explicit connectBrain command. The daemon never opens
/// a browser to repair a failed credential in a background task.
pub(super) async fn connect(stop: CancellationToken) -> Result<Vec<String>> {
    ensure!(
        cfg!(target_os = "macos"),
        "ChatGPT requires macOS Keychain."
    );
    let provider = Provider::production()?;
    tokio::select! {
        biased;
        _=stop.cancelled()=>bail!(REJECTED),
        result=timeout(Duration::from_secs(300),async {
            let tokens=provider.authorize_code(PORT,open_browser).await?;
            let credential=Credential::from_sign_in(&tokens)?;
            let models=provider.models(&credential.account_id,&tokens.access_token).await?;
            let _guard=ROTATION.lock().await;
            credential.save()?;
            Ok(models)
        })=>result.context(SIGN_IN_TIMEOUT)?
    }
}

pub(super) async fn access_token() -> Result<String> {
    let _guard = ROTATION.lock().await;
    let previous = Credential::parse(&secret(ACCOUNT, None).map_err(|_| anyhow!(RECONNECT))?)?;
    let original = previous.refresh_token.clone();
    let (credential, access) = Provider::production()?.refresh(previous).await?;
    if original != credential.refresh_token {
        credential.save()?;
    }
    Ok(access)
}

pub(crate) fn account_id() -> Result<String> {
    Ok(Credential::parse(&secret(ACCOUNT, None).map_err(|_| anyhow!(RECONNECT))?)?.account_id)
}

#[cfg(test)]
mod tests {
    use super::*;
    use axum::{Form, Json, extract::Query, routing::post};
    use serde_json::json;
    use std::collections::HashMap;

    type Fields = HashMap<String, String>;

    fn claims(value: Value) -> String {
        format!("local.{}.local", URL_SAFE_NO_PAD.encode(value.to_string()))
    }

    fn local_client() -> Client {
        Client::builder()
            .no_proxy()
            .timeout(Duration::from_secs(2))
            .redirect(reqwest::redirect::Policy::none())
            .build()
            .unwrap()
    }

    fn local_provider(base: &str) -> Provider<'_> {
        assert_eq!(Url::parse(base).unwrap().host_str(), Some("127.0.0.1"));
        Provider {
            issuer: base,
            api: base,
            client: local_client(),
        }
    }

    async fn fixture(routes: Router) -> (String, tokio::task::JoinHandle<()>) {
        let listener = TcpListener::bind(("127.0.0.1", 0)).await.unwrap();
        let base = format!("http://{}", listener.local_addr().unwrap());
        let handle = tokio::spawn(async move { axum::serve(listener, routes).await.unwrap() });
        (base, handle)
    }

    #[tokio::test]
    async fn explicit_local_flow_matches_pkce_and_limits_credential_to_keychain_fields() {
        let challenge = Arc::new(parking_lot::Mutex::new(Fields::new()));
        let check = challenge.clone();
        let app=Router::new().route("/oauth/token",post(move |Form(form):Form<Fields>|async move{
            let fields=check.lock();
            assert_eq!(form["grant_type"],"authorization_code");
            assert_eq!(form["client_id"],CLIENT_ID);
            assert_eq!(form["redirect_uri"],fields["redirect_uri"]);
            assert_eq!(form["code"],"local-code");
            let derived=URL_SAFE_NO_PAD.encode(Sha256::digest(form["code_verifier"].as_bytes()));
            assert_eq!(fields["code_challenge"],derived);
            Json(json!({"refresh_token":"local-refresh","access_token":"local-access",
                "id_token":claims(json!({"https://api.openai.com/auth":{"chatgpt_account_id":"local-account"},
                "email":"test@example.invalid"}))}))
        })).route("/models",get(|headers:HeaderMap,Query(query):Query<Fields>|async move{
            assert_eq!(query["client_version"],"1.0.0");
            assert_eq!(headers["originator"],"orb");
            assert_eq!(headers["chatgpt-account-id"],"local-account");
            assert_eq!(headers["authorization"],"Bearer local-access");
            Json(json!({"models":[{"slug":"small"},{"slug":"hidden","visibility":"hide"},{"slug":"large"},{"slug":"small"}]}))
        }));
        let (base, server) = fixture(app).await;
        let provider = local_provider(&base);
        let flow = provider.authorize_code(0, |target| async move {
            assert_eq!(target.path(), "/oauth/authorize");
            let fields = target.query_pairs().into_owned().collect::<Fields>();
            assert_eq!(fields["originator"], "orb");
            assert_eq!(fields["response_type"], "code");
            assert_eq!(fields["code_challenge_method"], "S256");
            assert_eq!(fields["state"].len(), 43);
            assert!(!fields.contains_key("code_verifier"));
            let redirect = &fields["redirect_uri"];
            assert_eq!(Url::parse(redirect)?.host_str(), Some("127.0.0.1"));
            *challenge.lock() = fields.clone();
            let state = &fields["state"];
            let client = local_client();
            for bad in [
                "state=wrong&code=bad".to_owned(),
                format!("state={state}&state={state}&code=bad"),
                format!("state={state}&code=bad&code=bad"),
            ] {
                let resp = client.get(format!("{redirect}?{bad}")).send().await?;
                assert_eq!(resp.status(), StatusCode::BAD_REQUEST);
            }
            let resp = client
                .get(format!("{redirect}?state={state}&code=local-code"))
                .send()
                .await?;
            assert_eq!(resp.status(), StatusCode::OK);
            assert_eq!(resp.headers()["cache-control"], "no-store");
            assert_eq!(resp.headers()["referrer-policy"], "no-referrer");
            let page = resp.text().await?;
            assert!(!page.contains(state) && !page.contains("local-code"));
            Ok(())
        });
        let tokens = timeout(Duration::from_secs(4), flow)
            .await
            .unwrap()
            .unwrap();
        let cred = Credential::from_sign_in(&tokens).unwrap();
        assert_eq!(
            serde_json::to_value(&cred).unwrap(),
            json!({
                "refresh_token":"local-refresh","account_id":"local-account","email":"test@example.invalid"
            })
        );
        assert_eq!(
            provider
                .models(&cred.account_id, &tokens.access_token)
                .await
                .unwrap(),
            ["small", "large"]
        );
        server.abort();
    }

    #[tokio::test]
    async fn refresh_rotates_with_retention_and_rejects_account_changes() {
        let app=Router::new().route("/oauth/token",post(|Form(form):Form<Fields>|async move{
            assert_eq!(form["grant_type"],"refresh_token");
            assert_eq!(form["client_id"],CLIENT_ID);
            match form["refresh_token"].as_str(){
                "previous"=>Json(json!({"access_token":"short-lived","refresh_token":"rotated"})).into_response(),
                "rotated"=>Json(json!({"access_token":"next"})).into_response(),
                "changed"=>Json(json!({"access_token":claims(json!({"https://api.openai.com/auth":{"chatgpt_account_id":"other"}}))})).into_response(),
                _=>(StatusCode::UNAUTHORIZED,"private diagnostic").into_response()
            }
        }));
        let (base, server) = fixture(app).await;
        let provider = local_provider(&base);
        let make = |value: &str| {
            Credential::parse(&json!({"refresh_token":value,"account_id":"example"}).to_string())
                .unwrap()
        };
        let (cred, access) = provider.refresh(make("previous")).await.unwrap();
        assert_eq!(access, "short-lived");
        assert_eq!(cred.refresh_token, "rotated");
        let (cred, access) = provider.refresh(cred).await.unwrap();
        assert_eq!(access, "next");
        assert_eq!(cred.refresh_token, "rotated");
        assert!(provider.refresh(make("changed")).await.is_err());
        assert_eq!(
            provider
                .refresh(make("rejected"))
                .await
                .err()
                .unwrap()
                .to_string(),
            REJECTED
        );
        server.abort();
    }

    #[test]
    fn metadata_fallback_does_not_allow_an_untrusted_refresh_destination() {
        let mut tokens = Tokens {
            id_token: "bad".into(),
            access_token: "opaque".into(),
            refresh_token: "x".into(),
        };
        assert!(Credential::from_sign_in(&tokens).is_err());
        tokens.access_token =
            claims(json!({"https://api.openai.com/auth":{"chatgpt_account_id":"abc"}}));
        assert_eq!(Credential::from_sign_in(&tokens).unwrap().account_id, "abc");
        for raw in [
            json!({"refresh_token":"ok","account_id":"abc","issuer":"https://example.invalid"}),
            json!({"refresh_token":"ok"}),
            json!({"refresh_token":"x","account_id":"a\nb"}),
        ] {
            assert!(Credential::parse(&raw.to_string()).is_err());
        }
    }

    #[tokio::test]
    async fn declined_callback_never_posts_a_token_request() {
        let (base, server) = fixture(Router::new()).await;
        let provider = local_provider(&base);
        let result = provider
            .authorize_code(0, |target| async move {
                let fields = target.query_pairs().into_owned().collect::<Fields>();
                let callback = format!(
                    "{}?state={}&error=denied&code=ignored",
                    fields["redirect_uri"], fields["state"]
                );
                local_client()
                    .get(callback)
                    .send()
                    .await?
                    .error_for_status()?;
                Ok(())
            })
            .await;
        assert_eq!(result.err().unwrap().to_string(), REJECTED);
        server.abort();
    }
}
