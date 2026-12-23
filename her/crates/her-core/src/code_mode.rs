//! `run_code`：模型写一段 JavaScript，在隔离的 QuickJS 里把多次工具调用串起来。
//! 中间结果留在脚本里，模型只看到脚本最后的输出。
//!
//! 脚本执行时握着 `tool_gate` 的写锁，所以里面的工具不用再拿锁（RwLock 不能重入）。
//! 某次调用需要人审批时，先放开这把锁，等答复后再拿回来。

use her_code::CodeError;
use her_code::HostError;
use her_code::Incoming;
use her_code::Launcher;
use her_code::ScriptRun;
use her_llm::JsonText;
use her_llm::ToolCall;
use her_llm::ToolResultMessage;
use her_llm::ToolSpec;
use her_llm::UserContent;
use her_llm::now_ms;
use her_protocol::EventMsg;
use her_tools::Tool;
use her_tools::ToolError;
use her_tools::ToolKind;
use her_tools::ToolOutput;
use serde_json::Value;
use serde_json::json;
use std::sync::Arc;
use std::sync::atomic::AtomicU32;
use std::sync::atomic::Ordering;
use std::time::Duration;
use std::time::Instant;

use crate::session::Session;
use crate::task::TaskCtx;
use crate::tool_exec::GateSlot;
use crate::tool_exec::run_nested;

pub(crate) const NAME: &str = "run_code";

const OUTPUT_CLIP: usize = 2_000;

pub(crate) struct RunCodeTool {
    spec: ToolSpec,
}

impl RunCodeTool {
    pub(crate) fn new() -> Self {
        Self {
            spec: ToolSpec {
                name: NAME.into(),
                description: "Run a JavaScript program that may call other tools. Intermediate tool results stay in the program and are not added to the conversation. Return the value the model should see, or call text(). searchTools(query) and describeTool(name) look up tools without counting as calls. The program cannot call run_code.".into(),
                parameters: json!({
                    "type": "object",
                    "properties": {
                        "code": {
                            "type": "string",
                            "description": "JavaScript statements. await tools.<name>(args) calls a tool. text(value) appends to the result. The return value is the result."
                        },
                        "timeout": {
                            "type": "integer",
                            "description": "Seconds for this run. The default and the maximum are the same as bash."
                        }
                    },
                    "required": ["code"]
                }),
            },
        }
    }
}

#[async_trait::async_trait]
impl Tool for RunCodeTool {
    fn spec(&self) -> &ToolSpec {
        &self.spec
    }

    /// 脚本本身不单独审批。里面每一次工具调用走原来的权限。
    fn kind(&self) -> ToolKind {
        ToolKind::ReadOnly
    }

    async fn execute(
        &self,
        _args: Value,
        _ctx: her_tools::ToolCtx,
    ) -> Result<ToolOutput, ToolError> {
        Err(ToolError::Failed(
            "run_code is handled by the kernel".into(),
        ))
    }
}

/// 按当前模型是否入选，把 `run_code` 放进或拿出工具表。始终放在末尾，刷新时顺序不变。
pub(crate) fn apply_run_code(tools: her_tools::ToolRegistry, offer: bool) -> her_tools::ToolRegistry {
    let mut next = her_tools::ToolRegistry::new();
    for name in tools.names() {
        if name == NAME {
            continue;
        }
        if let Some(tool) = tools.get(&name) {
            let _ = next.register(tool);
        }
    }
    if offer {
        let _ = next.register(Arc::new(RunCodeTool::new()));
    }
    next
}

pub(crate) async fn execute(
    session: &Arc<Session>,
    task: &TaskCtx,
    call: ToolCall,
) -> Arc<ToolResultMessage> {
    let started_at = Instant::now();
    session.emit(EventMsg::ToolRunning {
        call_id: call.id.clone(),
        parent_call_id: None,
    });
    let args = call.arguments.to_value();
    let code = strip_fence(args.get("code").and_then(Value::as_str).unwrap_or(""));
    if code.is_empty() {
        return finish(
            session,
            &call,
            "run_code needs a code string.".into(),
            true,
            Vec::new(),
            started_at,
        );
    }
    let timeout = timeout_secs(session, args.get("timeout").and_then(Value::as_u64));
    let max_calls = session.state.lock().code.max_calls.max(1);
    let slot = GateSlot::new(&session.tool_gate);
    // 整段脚本独占。里面的工具走 run_nested，不再拿这把锁。
    slot.acquire().await;
    let calls = AtomicU32::new(0);
    let mut script_calls = Vec::new();
    let mut texts = Vec::new();
    let parent = call.id.clone();
    let turn = task.turn();
    let mut left = Duration::from_secs(timeout).saturating_add(Duration::from_millis(500));
    let mut started = match ScriptRun::start(
        &Launcher::for_this_process(),
        code,
        Duration::from_secs(timeout),
    )
    .await
    {
        Ok(run) => run,
        Err(err) => {
            slot.release().await;
            return finish(
                session,
                &call,
                err.to_string(),
                true,
                script_calls,
                started_at,
            );
        }
    };
    let outcome = loop {
        match started.next(&mut left, &turn).await {
            Err(err) => break Err(err),
            Ok(Incoming::Text(text)) => texts.push(text),
            Ok(Incoming::Done { value, error }) => break Ok((texts, value, error)),
            Ok(Incoming::Call {
                call_id,
                method,
                params,
            }) => {
                let answered = answer_host(
                    session,
                    task,
                    &slot,
                    &parent,
                    &calls,
                    max_calls,
                    &method,
                    &params,
                    &mut script_calls,
                )
                .await;
                started.respond(call_id, answered);
            }
        }
    };
    slot.release().await;
    match outcome {
        Ok((_texts, _value, Some(message))) => {
            finish(session, &call, message, true, script_calls, started_at)
        }
        Ok((texts, value, None)) => finish(
            session,
            &call,
            join_output(&texts, value.as_deref()),
            false,
            script_calls,
            started_at,
        ),
        Err(CodeError::Cancelled) => finish(
            session,
            &call,
            "Cancelled by user.".into(),
            true,
            script_calls,
            started_at,
        ),
        Err(CodeError::Timeout(secs)) => finish(
            session,
            &call,
            format!("run_code timed out after {secs}s"),
            true,
            script_calls,
            started_at,
        ),
        Err(err) => finish(
            session,
            &call,
            err.to_string(),
            true,
            script_calls,
            started_at,
        ),
    }
}

#[allow(
    clippy::too_many_arguments,
    reason = "one host call needs the session, the gate, and the script's call budget together"
)]
async fn answer_host(
    session: &Arc<Session>,
    task: &TaskCtx,
    slot: &GateSlot<'_>,
    parent: &str,
    calls: &AtomicU32,
    max_calls: u32,
    method: &str,
    params: &Value,
    script_calls: &mut Vec<Value>,
) -> Result<Value, HostError> {
    match method {
        "search" => Ok(search(session, params)),
        "describe" => describe(
            session,
            params.get("name").and_then(Value::as_str).unwrap_or(""),
        ),
        "tool" => {
            let name = params
                .get("name")
                .and_then(Value::as_str)
                .unwrap_or("")
                .to_string();
            if name == NAME {
                return Err(HostError::failed("run_code cannot call itself"));
            }
            let n = calls.fetch_add(1, Ordering::Relaxed);
            if n >= max_calls {
                return Err(HostError::limit(max_calls));
            }
            let arguments = params
                .get("arguments")
                .cloned()
                .unwrap_or_else(|| json!({}));
            let inner = ToolCall {
                id: format!("{parent}:{}", n + 1),
                name,
                arguments: JsonText::from(arguments),
                arguments_error: None,
                provider_data: None,
            };
            let began = Instant::now();
            let result = run_nested(session, task, inner, parent, slot).await;
            script_calls.push(summary_of(&result, began.elapsed().as_millis() as u64));
            if result.is_error {
                Err(HostError::failed(clip(&result.text_content(), OUTPUT_CLIP)))
            } else {
                Ok(Value::String(result.text_content()))
            }
        }
        other => Err(HostError::failed(format!("unknown host method {other}"))),
    }
}

fn timeout_secs(session: &Session, requested: Option<u64>) -> u64 {
    let max = session.config.bash_max_timeout.as_secs().max(1);
    let default = session.config.bash_default_timeout.as_secs().clamp(1, max);
    requested.unwrap_or(default).clamp(1, max)
}

fn search(session: &Session, params: &Value) -> Value {
    let query = params
        .get("query")
        .and_then(Value::as_str)
        .unwrap_or("")
        .trim()
        .to_lowercase();
    let limit = params
        .get("limit")
        .and_then(Value::as_u64)
        .unwrap_or(20)
        .clamp(1, 50) as usize;
    let mut hits = Vec::new();
    for spec in session.tools().specs() {
        if spec.name == NAME {
            continue;
        }
        let hay = format!("{} {}", spec.name, spec.description).to_lowercase();
        if query.is_empty() || hay.contains(&query) {
            hits.push(json!({ "name": spec.name, "description": spec.description }));
        }
        if hits.len() >= limit {
            break;
        }
    }
    Value::Array(hits)
}

fn describe(session: &Session, name: &str) -> Result<Value, HostError> {
    let tools = session.tools();
    let Some(tool) = session.tool(&tools, name) else {
        return Err(HostError::failed(format!("unknown tool {name}")));
    };
    let spec = tool.spec();
    Ok(json!({
        "name": spec.name,
        "description": spec.description,
        "parameters": spec.parameters,
    }))
}

fn summary_of(result: &ToolResultMessage, ms: u64) -> Value {
    json!({
        "call_id": result.call_id,
        "name": result.tool_name,
        "ok": !result.is_error,
        "ms": ms,
        "output": clip(&result.text_content(), OUTPUT_CLIP),
    })
}

fn finish(
    session: &Session,
    call: &ToolCall,
    text: String,
    is_error: bool,
    script_calls: Vec<Value>,
    started_at: Instant,
) -> Arc<ToolResultMessage> {
    let result = Arc::new(ToolResultMessage {
        call_id: call.id.clone(),
        tool_name: NAME.into(),
        content: vec![UserContent::Text { text }],
        is_error,
        details: Some(JsonText::from(json!({ "script_calls": script_calls }))),
        ts: now_ms(),
        duration_ms: Some(started_at.elapsed().as_millis() as u64),
    });
    session.emit(EventMsg::ToolCompleted {
        call_id: call.id.clone(),
        result: result.clone(),
        parent_call_id: None,
    });
    result
}

fn join_output(texts: &[String], value: Option<&str>) -> String {
    let mut out = texts.concat();
    if let Some(value) = value {
        if !out.is_empty() && !out.ends_with('\n') {
            out.push('\n');
        }
        out.push_str(value);
    }
    if out.is_empty() {
        out.push_str("(no output)");
    }
    clip_owned(out, 64 << 10)
}

fn clip(text: &str, max: usize) -> String {
    clip_owned(text.to_string(), max)
}

fn clip_owned(mut text: String, max: usize) -> String {
    if text.len() <= max {
        return text;
    }
    let mut end = max;
    while end > 0 && !text.is_char_boundary(end) {
        end -= 1;
    }
    text.truncate(end);
    text.push_str("\n...[output truncated]");
    text
}

/// 模型有时会带一层 markdown 围栏。只剥一层。
fn strip_fence(code: &str) -> &str {
    let trimmed = code.trim();
    let Some(rest) = trimmed.strip_prefix("```") else {
        return trimmed;
    };
    let rest = rest
        .strip_prefix("javascript")
        .or_else(|| rest.strip_prefix("js"))
        .unwrap_or(rest);
    let rest = rest.strip_prefix('\n').unwrap_or(rest.trim_start());
    rest.strip_suffix("```").unwrap_or(rest).trim()
}
