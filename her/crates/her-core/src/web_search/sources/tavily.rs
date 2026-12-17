//! Tavily (https://docs.tavily.com/documentation/api-reference/endpoint/search). A basic search
//! costs one credit; the service's own answer and raw pages stay off.
//!
//! 密钥原样送出，不做长度或前缀校验。`tvly-dev-` / `tvly-prod-`（第二段连字符，约 58 个字符）都是合法 key。
//! 先用 `Authorization: Bearer`，只有服务把这次调用当成密钥被拒时，才改用 JSON 里的 `api_key` 再试一次。

use async_trait::async_trait;
use her_protocol::web_search::WebSearchNeeds;
use serde_json::Value;
use serde_json::json;

use super::Adapter;
use super::Found;
use super::Net;
use super::Recency;
use super::SearchError;
use super::SearchRequest;
use super::Spec;
use super::opt_text;
use super::text_of;
use crate::web_search::pipeline::MAX_RESULTS;
use crate::web_search::pipeline::RawHit;

pub(super) struct Tavily;

static SPEC: Spec = Spec {
    id: "tavily",
    name: "Tavily",
    needs: WebSearchNeeds::Key,
    env: Some("TAVILY_API_KEY"),
    key_url: Some("https://app.tavily.com/home"),
    endpoint: "https://api.tavily.com",
};

fn body(request: &SearchRequest) -> Value {
    let mut body = json!({
        "query": request.query,
        "max_results": MAX_RESULTS,
        "search_depth": "basic",
        "include_published_date": true,
    });
    if !request.allowed.is_empty() {
        body["include_domains"] = json!(request.allowed);
    }
    if !request.blocked.is_empty() {
        body["exclude_domains"] = json!(request.blocked);
    }
    if let Some(recency) = request.recency {
        body["time_range"] = json!(match recency {
            Recency::Day => "day",
            Recency::Week => "week",
            Recency::Month => "month",
            Recency::Year => "year",
        });
    }
    body
}

fn parse(answer: &Value) -> Result<Vec<RawHit>, SearchError> {
    let results = answer.get("results").and_then(Value::as_array).ok_or_else(|| SearchError::BadResponse("no results".into()))?;
    Ok(results
        .iter()
        .map(|result| RawHit {
            title: text_of(result, "title"),
            url: text_of(result, "url"),
            date: opt_text(result, "published_date"),
            passages: opt_text(result, "content").into_iter().collect(),
        })
        .collect())
}

#[async_trait]
impl Adapter for Tavily {
    fn spec(&self) -> &'static Spec {
        &SPEC
    }

    async fn search(&self, request: &SearchRequest, net: &Net) -> Result<Found, SearchError> {
        // 去掉首尾空白，但保留中间的连字符。不要按 `^tvly-[A-Za-z0-9]{32}$` 这类旧格式截断。
        let key = net.key.as_deref().map(str::trim).unwrap_or("");
        let value = match self.ask(request, net, key, false).await {
            Ok(value) => value,
            // 空 key，或不是密钥被拒（例如 HTML 403），不再改用 body。
            Err(error) if key.is_empty() || !matches!(error, SearchError::Auth(_)) => return Err(error),
            // Bearer 被当成密钥错误时，同一份 query 用 body 里的 api_key 再试。第二次仍是密钥错误就保留第一次的说明。
            Err(error) => match self.ask(request, net, key, true).await {
                Ok(value) => value,
                Err(SearchError::Auth(_)) => return Err(error),
                Err(other) => return Err(other),
            },
        };
        Ok(Found { hits: parse(&value)?, recency_applied: true })
    }
}

impl Tavily {
    async fn ask(&self, request: &SearchRequest, net: &Net, key: &str, in_body: bool) -> Result<Value, SearchError> {
        let mut payload = body(request);
        let url = format!("{}/search", net.endpoint.trim_end_matches('/'));
        let mut call = net.http.post(url);
        if in_body {
            payload["api_key"] = json!(key);
        } else {
            call = call.bearer_auth(key);
        }
        let (status, bytes) = super::read_body(call.json(&payload)).await?;
        super::decode(status, &bytes, classify)
    }
}

/// 只有 401，或正文明确说密钥无效的 403，才算密钥被拒。其它 403（例如边缘节点返回的 HTML）不是无效 key。
fn classify(status: u16, body: &str) -> SearchError {
    match status {
        401 => SearchError::Auth(super::http_detail(status, body)),
        403 if super::mentions_quota(body) => SearchError::Quota,
        403 if key_was_rejected(body) => SearchError::Auth(super::http_detail(status, body)),
        403 => SearchError::Unreachable(super::http_detail(status, body)),
        other => super::status_error(other, body),
    }
}

fn key_was_rejected(body: &str) -> bool {
    let lower = body.to_lowercase();
    lower.contains("invalid api key") || lower.contains("missing or invalid") || lower.contains("unauthorized") || lower.contains("api key")
}

#[cfg(test)]
mod tests {
    use super::super::Adapter;
    use super::*;

    #[test]
    fn filters_go_as_the_service_names_them() {
        let request = SearchRequest {
            query: "q".into(),
            allowed: vec!["a.cn".into()],
            blocked: vec!["b.cn".into()],
            recency: Some(Recency::Week),
            ..SearchRequest::default()
        };
        let b = body(&request);
        assert_eq!(b["include_domains"], json!(["a.cn"]));
        assert_eq!(b["exclude_domains"], json!(["b.cn"]));
        assert_eq!(b["time_range"], "week");
        assert_eq!(b["search_depth"], "basic");
        assert!(b.get("include_answer").is_none());
    }

    #[test]
    fn its_answer_parses() {
        let hits = parse(&json!({"query": "q", "results": [{"title": "t", "url": "https://a.test", "content": "c", "score": 0.9, "published_date": "2026-10-30"}], "response_time": 1.2})).unwrap();
        assert_eq!(hits[0].passages, ["c"]);
        assert_eq!(hits[0].date.as_deref(), Some("2026-10-30"));
        assert!(matches!(parse(&json!({"detail": "x"})), Err(SearchError::BadResponse(_))));
    }

    /// 58 个字符、带第二段连字符。假 key，只用来确认客户端不会按旧的 `tvly-` + 32 位截断。
    fn shaped(prefix: &str, fill: char) -> String {
        let mut key = prefix.to_string();
        key.push_str(&fill.to_string().repeat(58 - prefix.len()));
        assert_eq!(key.len(), 58);
        assert!(key.chars().all(|c| c.is_ascii_alphanumeric() || c == '-'));
        key
    }

    fn dev_key() -> String {
        shaped("tvly-dev-", 'a')
    }

    fn prod_key() -> String {
        shaped("tvly-prod-", 'b')
    }

    #[tokio::test]
    async fn a_58_char_tvly_dev_key_is_sent_whole_when_bearer_is_refused() {
        let key = dev_key();
        let endpoint = serve(Script::BodySavesBearer, key.clone());
        // 首尾空白不能把第二段连字符一起裁掉。
        let found = search_at(&endpoint, &format!(" {key}\n")).await.unwrap();
        assert_eq!(found.hits.len(), 1);
    }

    #[tokio::test]
    async fn a_58_char_tvly_prod_key_is_sent_whole_as_bearer() {
        let key = prod_key();
        let endpoint = serve(Script::BearerOk, key.clone());
        let found = search_at(&endpoint, &key).await.unwrap();
        assert_eq!(found.hits.len(), 1);
    }

    #[tokio::test]
    async fn an_html_403_is_not_an_invalid_key() {
        let endpoint = serve(Script::Html403, dev_key());
        match search_at(&endpoint, &dev_key()).await {
            Err(SearchError::Unreachable(text)) => assert!(text.contains("403"), "{text}"),
            other => panic!("expected a non-auth failure, got {other:?}"),
        }
    }

    #[tokio::test]
    async fn a_401_from_both_auth_styles_stays_an_invalid_key() {
        let endpoint = serve(Script::Both401, dev_key());
        match search_at(&endpoint, &dev_key()).await {
            Err(SearchError::Auth(text)) => assert!(text.contains("invalid API key"), "{text}"),
            other => panic!("expected the key to be refused, got {other:?}"),
        }
    }

    async fn search_at(endpoint: &str, key: &str) -> Result<Found, SearchError> {
        let http = reqwest::Client::builder().use_preconfigured_tls(her_llm::tls_client_config().expect("tls")).timeout(std::time::Duration::from_secs(3)).build().expect("http client");
        let net = Net { http, key: Some(key.to_string()), endpoint: endpoint.to_string(), cancel: tokio_util::sync::CancellationToken::new() };
        Tavily.search(&SearchRequest { query: "news today".into(), ..SearchRequest::default() }, &net).await
    }

    #[derive(Clone, Copy)]
    enum Script {
        /// Bearer 一律 401；只有 body 里的 api_key 等于完整 key 才 200。
        BodySavesBearer,
        /// 只有完整 key 的 Bearer 才 200。
        BearerOk,
        Html403,
        Both401,
    }

    fn serve(script: Script, key: String) -> String {
        let listener = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
        let addr = listener.local_addr().unwrap();
        listener.set_nonblocking(true).unwrap();
        let want = match script {
            Script::BodySavesBearer | Script::Both401 => 2,
            Script::BearerOk | Script::Html403 => 1,
        };
        std::thread::spawn(move || {
            let mut done = 0;
            let deadline = std::time::Instant::now() + std::time::Duration::from_secs(5);
            while done < want && std::time::Instant::now() < deadline {
                match listener.accept() {
                    Ok((mut stream, _)) => {
                        if let Some((head, body)) = read_http(&mut stream) {
                            let (status, payload) = answer(script, &key, &head, &body);
                            write_http(&mut stream, status, payload);
                        }
                        done += 1;
                    }
                    Err(error) if error.kind() == std::io::ErrorKind::WouldBlock => std::thread::sleep(std::time::Duration::from_millis(5)),
                    Err(_) => break,
                }
            }
        });
        format!("http://{addr}")
    }

    fn answer(script: Script, key: &str, head: &str, body: &str) -> (u16, &'static str) {
        let auth = header(head, "authorization").unwrap_or("");
        let bearer = auth.strip_prefix("Bearer ").unwrap_or("");
        let api = serde_json::from_str::<Value>(body).ok().and_then(|value| value.get("api_key").and_then(Value::as_str).map(str::to_string)).unwrap_or_default();
        let ok = r#"{"results":[{"title":"t","url":"https://a.test","content":"c"}]}"#;
        let denied = r#"{"detail":{"error":"Unauthorized: missing or invalid API key."}}"#;
        match script {
            Script::BodySavesBearer if api == key && auth.is_empty() => (200, ok),
            Script::BodySavesBearer => (401, denied),
            Script::BearerOk if bearer == key => (200, ok),
            Script::BearerOk => (401, denied),
            Script::Html403 => (403, "<html>Request blocked</html>"),
            Script::Both401 => (401, denied),
        }
    }

    fn header<'a>(head: &'a str, name: &str) -> Option<&'a str> {
        head.lines().find_map(|line| {
            let (got, value) = line.split_once(':')?;
            got.eq_ignore_ascii_case(name).then_some(value.trim())
        })
    }

    fn read_http(stream: &mut std::net::TcpStream) -> Option<(String, String)> {
        use std::io::Read;
        stream.set_read_timeout(Some(std::time::Duration::from_secs(2))).ok()?;
        let mut buf = Vec::new();
        let mut tmp = [0u8; 4096];
        let header_at = loop {
            if let Some(pos) = buf.windows(4).position(|window| window == b"\r\n\r\n") {
                break pos;
            }
            match stream.read(&mut tmp) {
                Ok(0) | Err(_) => return None,
                Ok(n) => buf.extend_from_slice(&tmp[..n]),
            }
            if buf.len() > 1024 * 1024 {
                return None;
            }
        };
        let head = String::from_utf8_lossy(&buf[..header_at]).to_string();
        let mut body = buf[header_at + 4..].to_vec();
        let need = header(&head, "content-length").and_then(|text| text.parse::<usize>().ok()).unwrap_or(0);
        while body.len() < need {
            match stream.read(&mut tmp) {
                Ok(0) | Err(_) => break,
                Ok(n) => body.extend_from_slice(&tmp[..n]),
            }
        }
        let body = String::from_utf8_lossy(&body[..need.min(body.len())]).to_string();
        Some((head, body))
    }

    fn write_http(stream: &mut std::net::TcpStream, status: u16, payload: &str) {
        use std::io::Write;
        let bytes = format!("HTTP/1.1 {status} X\r\nContent-Type: application/json\r\nContent-Length: {}\r\nConnection: close\r\n\r\n{payload}", payload.len());
        stream.write_all(bytes.as_bytes()).ok();
        stream.shutdown(std::net::Shutdown::Both).ok();
    }
}
