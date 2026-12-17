//! QuickJS isolate. No filesystem, network, or timers are installed. Host calls pause the
//! script timeout so an approval wait does not burn it.

use rquickjs::AsyncContext;
use rquickjs::AsyncRuntime;
use rquickjs::CatchResultExt;
use rquickjs::Ctx;
use rquickjs::Function;
use rquickjs::Promise;
use rquickjs::Value as JsValue;
use rquickjs::function::Async;
use serde_json::Value;
use serde_json::json;
use std::collections::HashMap;
use std::sync::Arc;
use std::sync::atomic::AtomicBool;
use std::sync::atomic::AtomicU64;
use std::sync::atomic::AtomicUsize;
use std::sync::atomic::Ordering;
use std::time::Duration;
use std::time::Instant;
use tokio::io::AsyncRead;
use tokio::io::AsyncWrite;
use tokio::sync::mpsc;
use tokio::sync::oneshot;

use crate::protocol::ExecError;
use crate::protocol::HostError;
use crate::protocol::HostToWorker;
use crate::protocol::WorkerToHost;
use crate::protocol::read_frame;
use crate::protocol::write_frame;

const SDK_JS: &str = include_str!("sdk.js");
const MEMORY_LIMIT_BYTES: usize = 64 << 20;
const STACK_LIMIT_BYTES: usize = 2 << 20;
const MAX_OUTPUT_BYTES: usize = 64 << 10;

type PendingMap = Arc<parking_lot::Mutex<HashMap<u64, oneshot::Sender<Result<Value, HostError>>>>>;

struct Bridge {
    out_tx: mpsc::UnboundedSender<WorkerToHost>,
    pending: PendingMap,
    next_call_id: AtomicU64,
    text_bytes: AtomicUsize,
    text_truncated: AtomicBool,
    /// Remaining script time, paused while a host call is in flight.
    remaining_ms: AtomicU64,
    deadline: parking_lot::Mutex<Option<Instant>>,
    interrupted: AtomicBool,
    /// Set when the host stops the script (call limit). Shown instead of a timeout.
    stop_reason: parking_lot::Mutex<Option<String>>,
}

impl Bridge {
    fn new(out_tx: mpsc::UnboundedSender<WorkerToHost>, pending: PendingMap) -> Self {
        Self {
            out_tx,
            pending,
            next_call_id: AtomicU64::new(1),
            text_bytes: AtomicUsize::new(0),
            text_truncated: AtomicBool::new(false),
            remaining_ms: AtomicU64::new(0),
            deadline: parking_lot::Mutex::new(None),
            interrupted: AtomicBool::new(false),
            stop_reason: parking_lot::Mutex::new(None),
        }
    }

    fn arm(&self, timeout_ms: u64) {
        self.text_bytes.store(0, Ordering::Relaxed);
        self.text_truncated.store(false, Ordering::Relaxed);
        self.interrupted.store(false, Ordering::SeqCst);
        *self.stop_reason.lock() = None;
        self.remaining_ms
            .store(timeout_ms.max(10), Ordering::SeqCst);
        *self.deadline.lock() = Some(Instant::now() + Duration::from_millis(timeout_ms.max(10)));
    }

    /// Host calls don't count against the script timeout.
    fn pause(&self) {
        let left = self
            .deadline
            .lock()
            .take()
            .map(|at| at.saturating_duration_since(Instant::now()));
        if let Some(left) = left {
            self.remaining_ms.store(
                left.as_millis().min(u128::from(u64::MAX)) as u64,
                Ordering::SeqCst,
            );
        }
    }

    fn resume(&self) {
        let left = Duration::from_millis(self.remaining_ms.load(Ordering::SeqCst).max(10));
        *self.deadline.lock() = Some(Instant::now() + left);
    }
}

/// `her code worker`: one isolate on stdin and stdout.
pub async fn run_stdio_worker() -> std::io::Result<()> {
    run_worker(tokio::io::stdin(), tokio::io::stdout()).await
}

pub async fn run_worker<R, W>(mut reader: R, mut writer: W) -> std::io::Result<()>
where
    R: AsyncRead + Send + Unpin + 'static,
    W: AsyncWrite + Send + Unpin + 'static,
{
    let (out_tx, mut out_rx) = mpsc::unbounded_channel::<WorkerToHost>();
    let writer_task = tokio::spawn(async move {
        while let Some(msg) = out_rx.recv().await {
            if write_frame(&mut writer, &msg).await.is_err() {
                break;
            }
        }
    });

    let pending: PendingMap = Arc::new(parking_lot::Mutex::new(HashMap::new()));
    let (cmd_tx, mut cmd_rx) = mpsc::unbounded_channel::<HostToWorker>();
    let pending_reader = pending.clone();
    let reader_task = tokio::spawn(async move {
        while let Ok(Some(msg)) = read_frame::<_, HostToWorker>(&mut reader).await {
            match msg {
                HostToWorker::HostResponse {
                    call_id,
                    result,
                    error,
                } => {
                    if let Some(tx) = pending_reader.lock().remove(&call_id) {
                        let _ = tx.send(match error {
                            Some(err) => Err(err),
                            None => Ok(result.unwrap_or(Value::Null)),
                        });
                    }
                }
                HostToWorker::Shutdown => {
                    let _ = cmd_tx.send(HostToWorker::Shutdown);
                    break;
                }
                other => {
                    if cmd_tx.send(other).is_err() {
                        break;
                    }
                }
            }
        }
        let drained: Vec<_> = pending_reader.lock().drain().map(|(_, tx)| tx).collect();
        for tx in drained {
            let _ = tx.send(Err(HostError::failed("host connection closed")));
        }
    });

    let bridge = Arc::new(Bridge::new(out_tx.clone(), pending));
    let (rt, ctx) = build_context(bridge.clone())
        .await
        .map_err(std::io::Error::other)?;

    while let Some(cmd) = cmd_rx.recv().await {
        match cmd {
            HostToWorker::Exec {
                id,
                code,
                timeout_ms,
            } => {
                bridge.arm(timeout_ms);
                let result = exec_code(&ctx, &code).await;
                *bridge.deadline.lock() = None;
                let reason = bridge.stop_reason.lock().clone();
                let was_interrupted = bridge.interrupted.swap(false, Ordering::SeqCst);
                let done = match (reason, result) {
                    (None, Ok(value)) => WorkerToHost::ExecDone {
                        id,
                        value,
                        error: None,
                    },
                    (Some(message), _) => WorkerToHost::ExecDone {
                        id,
                        value: None,
                        error: Some(ExecError { message }),
                    },
                    (None, Err(_err)) if was_interrupted => WorkerToHost::ExecDone {
                        id,
                        value: None,
                        error: Some(ExecError {
                            message: format!(
                                "run_code timed out after {}s",
                                timeout_ms.div_ceil(1000)
                            ),
                        }),
                    },
                    (None, Err(err)) => WorkerToHost::ExecDone {
                        id,
                        value: None,
                        error: Some(err),
                    },
                };
                if out_tx.send(done).is_err() {
                    break;
                }
            }
            HostToWorker::Shutdown | HostToWorker::HostResponse { .. } => break,
        }
    }

    drop(ctx);
    drop(rt);
    drop(out_tx);
    reader_task.abort();
    let _ = writer_task.await;
    Ok(())
}

async fn build_context(bridge: Arc<Bridge>) -> Result<(AsyncRuntime, AsyncContext), String> {
    let rt = AsyncRuntime::new().map_err(|e| format!("failed to create QuickJS runtime: {e}"))?;
    rt.set_memory_limit(MEMORY_LIMIT_BYTES).await;
    rt.set_max_stack_size(STACK_LIMIT_BYTES).await;
    let interrupt = bridge.clone();
    rt.set_interrupt_handler(Some(Box::new(move || {
        let expired = interrupt
            .deadline
            .lock()
            .is_some_and(|at| Instant::now() >= at);
        let stopped = interrupt.stop_reason.lock().is_some();
        if expired || stopped {
            interrupt.interrupted.store(true, Ordering::SeqCst);
        }
        expired || stopped
    })))
    .await;
    let ctx = AsyncContext::full(&rt)
        .await
        .map_err(|e| format!("failed to create QuickJS context: {e}"))?;

    ctx.with(|ctx| -> rquickjs::Result<()> {
        let globals = ctx.globals();
        let b_call = bridge.clone();
        let call_fn = Function::new(
            ctx.clone(),
            Async(move |method: String, params_json: String| {
                let bridge = b_call.clone();
                async move {
                    let params: Value =
                        serde_json::from_str(&params_json).unwrap_or_else(|_| json!({}));
                    let call_id = bridge.next_call_id.fetch_add(1, Ordering::Relaxed);
                    let (tx, rx) = oneshot::channel();
                    bridge.pending.lock().insert(call_id, tx);
                    bridge.pause();
                    if bridge
                        .out_tx
                        .send(WorkerToHost::HostCall {
                            call_id,
                            method,
                            params,
                        })
                        .is_err()
                    {
                        bridge.pending.lock().remove(&call_id);
                        bridge.resume();
                        return json!({ "error": HostError::failed("host channel closed") })
                            .to_string();
                    }
                    let answered = rx
                        .await
                        .unwrap_or_else(|_| Err(HostError::failed("host call cancelled")));
                    // 超限要停掉整个脚本，不能让 catch 之后继续调工具。
                    if let Err(err) = &answered
                        && err.is_limit()
                    {
                        *bridge.stop_reason.lock() = Some(err.message.clone());
                    }
                    bridge.resume();
                    match answered {
                        Ok(result) => json!({ "result": result }).to_string(),
                        Err(err) => json!({ "error": err }).to_string(),
                    }
                }
            }),
        )?;
        globals.set("__her_call", call_fn)?;

        let b_write = bridge.clone();
        let write_fn = Function::new(ctx.clone(), move |text: String| {
            let prev = b_write.text_bytes.fetch_add(text.len(), Ordering::Relaxed);
            if prev >= MAX_OUTPUT_BYTES {
                if !b_write.text_truncated.swap(true, Ordering::Relaxed) {
                    let _ = b_write.out_tx.send(WorkerToHost::OutputText {
                        text: "\n...[output truncated]".into(),
                    });
                }
                return;
            }
            let room = MAX_OUTPUT_BYTES - prev;
            if text.len() <= room {
                let _ = b_write.out_tx.send(WorkerToHost::OutputText { text });
                return;
            }
            let mut end = room;
            while end > 0 && !text.is_char_boundary(end) {
                end -= 1;
            }
            let mut clipped = text[..end].to_string();
            clipped.push_str("\n...[output truncated]");
            b_write.text_truncated.store(true, Ordering::Relaxed);
            let _ = b_write
                .out_tx
                .send(WorkerToHost::OutputText { text: clipped });
        })?;
        globals.set("__her_write", write_fn)?;
        ctx.eval::<(), _>(SDK_JS)?;
        Ok(())
    })
    .await
    .map_err(|e| format!("failed to initialize QuickJS SDK: {e}"))?;
    Ok((rt, ctx))
}

async fn exec_code(ctx: &AsyncContext, code: &str) -> Result<Option<String>, ExecError> {
    let wrapped = format!("(async () => {{\n{code}\n}})()");
    ctx.async_with(async |ctx| {
        let promise: Promise = match ctx.eval::<Promise, _>(wrapped.as_str()).catch(&ctx) {
            Ok(p) => p,
            Err(caught) => return Err(format_caught(&ctx, caught)),
        };
        let value: JsValue = match promise.into_future::<JsValue>().await.catch(&ctx) {
            Ok(v) => v,
            Err(caught) => return Err(format_caught(&ctx, caught)),
        };
        if value.is_undefined() {
            return Ok(None);
        }
        Ok(Some(format_js_value(&ctx, value)))
    })
    .await
    .map_err(|e| ExecError {
        message: format!("JS runtime job error: {e}"),
    })?
}

fn format_js_value<'js>(ctx: &Ctx<'js>, value: JsValue<'js>) -> String {
    if let Some(s) = value.as_string().and_then(|s| s.to_string().ok()) {
        return s;
    }
    if let Ok(Some(json_str)) = ctx.json_stringify(value.clone())
        && let Ok(s) = json_str.to_string()
    {
        return s;
    }
    format!("{value:?}")
}

fn format_caught<'js>(ctx: &Ctx<'js>, caught: rquickjs::CaughtError<'js>) -> ExecError {
    let message = match caught {
        rquickjs::CaughtError::Exception(exc) => exc
            .message()
            .filter(|m| !m.is_empty())
            .unwrap_or_else(|| format!("{exc}")),
        other => other.to_string(),
    };
    let _ = ctx;
    ExecError { message }
}
