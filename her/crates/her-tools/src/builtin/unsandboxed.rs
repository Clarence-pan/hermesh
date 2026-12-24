//! 沙箱外 bash：把请求交给 hermeshd，由它在 sandbox-exec 之外执行。

use async_trait::async_trait;
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::json;
use std::io::{Read, Write};
use std::time::Duration;

use crate::tool::ConversationId;
use crate::tool::ToolCtx;
use crate::tool::ToolError;
use crate::tool::ToolKind;
use crate::tool::ToolOutput;
use crate::typed::TypedTool;

pub const ENV_SOCKET: &str = "HERMESH_UNSANDBOXED_SOCKET";
pub const ENV_HER_TOKEN: &str = "HERMESH_UNSANDBOXED_HER_TOKEN";

/// 仅当 hermeshd 注入了桥接环境变量时才注册该工具。
pub fn available() -> bool {
    std::env::var_os(ENV_SOCKET).is_some() && std::env::var_os(ENV_HER_TOKEN).is_some()
}

#[derive(Clone, Default)]
pub struct UnsandboxedBashTool;

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UnsandboxedBashArgs {
    /// The bash command to execute on the host, outside sandbox-exec.
    pub command: String,
    /// Why this command must run outside the sandbox. Empty or whitespace is rejected.
    pub reason: String,
    /// Working directory. Defaults to the session workspace.
    #[serde(default)]
    pub cwd: Option<String>,
    /// Timeout in milliseconds.
    #[serde(default, deserialize_with = "crate::de::opt_u64")]
    pub timeout_ms: Option<u64>,
    /// Timeout in seconds.
    #[serde(default, deserialize_with = "crate::de::opt_u64")]
    pub timeout_seconds: Option<u64>,
}

#[async_trait]
impl TypedTool for UnsandboxedBashTool {
    type Args = UnsandboxedBashArgs;
    const NAME: &'static str = "run_unsandboxed_bash";
    const DESCRIPTION: &'static str = "Run a bash command on the host outside macOS sandbox-exec. \
        Use this only when the sandboxed bash tool cannot do the job. command and reason are required. \
        Every call waits for the owner to Allow Once or Deny; there is no always-allow.";

    fn kind(&self) -> ToolKind {
        ToolKind::Mutating
    }

    fn guidelines(&self) -> &[&'static str] {
        &[
            "Use run_unsandboxed_bash only when a command cannot run inside sandbox-exec. Always fill reason with why the sandbox cannot run it.",
        ]
    }

    async fn check(&self, args: &Self::Args, _ctx: &ToolCtx) -> Result<(), ToolError> {
        if args.command.trim().is_empty() {
            return Err(ToolError::InvalidArgs("command is empty".into()));
        }
        if args.reason.trim().is_empty() {
            return Err(ToolError::InvalidArgs("reason is empty".into()));
        }
        Ok(())
    }

    async fn run(&self, args: UnsandboxedBashArgs, ctx: ToolCtx) -> Result<ToolOutput, ToolError> {
        if args.command.trim().is_empty() {
            return Err(ToolError::InvalidArgs("command is empty".into()));
        }
        if args.reason.trim().is_empty() {
            return Err(ToolError::InvalidArgs("reason is empty".into()));
        }
        let sock = std::env::var(ENV_SOCKET)
            .map_err(|_| ToolError::Failed("unsandboxed bridge is not available".into()))?;
        let token = std::env::var(ENV_HER_TOKEN)
            .map_err(|_| ToolError::Failed("unsandboxed bridge is not available".into()))?;
        let cwd = args
            .cwd
            .as_deref()
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .map(|s| s.to_string())
            .unwrap_or_else(|| ctx.env.cwd().display().to_string());
        let conversation = ctx
            .session_state
            .get::<ConversationId>()
            .map(|c| c.0.clone())
            .unwrap_or_default();
        let body = json!({
            "token": token,
            "conversation_id": conversation,
            "command": args.command,
            "reason": args.reason,
            "cwd": cwd,
            "timeout_ms": args.timeout_ms,
            "timeout_seconds": args.timeout_seconds,
        });
        let cancel = ctx.cancel.clone();
        let text = tokio::task::spawn_blocking(move || post_unix(&sock, &token, &body.to_string()))
            .await
            .map_err(|e| ToolError::Failed(e.to_string()))??;
        if cancel.is_cancelled() {
            return Err(ToolError::Cancelled);
        }
        if text.contains("\"denied\":true") || text.contains("\"denied\": true") {
            return Ok(ToolOutput::error(text));
        }
        Ok(ToolOutput::text(text))
    }
}

fn post_unix(sock: &str, token: &str, body: &str) -> Result<String, ToolError> {
    #[cfg(unix)]
    {
        use std::os::unix::net::UnixStream;
        let mut stream = UnixStream::connect(sock)?;
        stream.set_read_timeout(Some(Duration::from_secs(35 * 60)))?;
        stream.set_write_timeout(Some(Duration::from_secs(30)))?;
        let req = format!(
            "POST /run HTTP/1.1\r\nHost: hermeshd\r\nAuthorization: Bearer {token}\r\nContent-Type: application/json\r\nContent-Length: {}\r\nConnection: close\r\n\r\n{body}",
            body.len()
        );
        stream.write_all(req.as_bytes())?;
        let mut buf = Vec::new();
        stream.read_to_end(&mut buf)?;
        let raw = String::from_utf8_lossy(&buf);
        if let Some((_, rest)) = raw.split_once("\r\n\r\n") {
            return Ok(rest.to_string());
        }
        Ok(raw.into_owned())
    }
    #[cfg(not(unix))]
    {
        let _ = (sock, token, body);
        Err(ToolError::Failed(
            "unsandboxed bridge needs a Unix socket".into(),
        ))
    }
}
