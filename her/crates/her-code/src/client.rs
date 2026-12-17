//! Drives one `run_code` script. Host calls are answered one at a time so the kernel can drop
//! its tool lock only around an approval wait.

use serde_json::Value;
use std::ops::AsyncFnMut;
use std::path::PathBuf;
use std::process::Stdio;
use std::time::Duration;
use tokio::io::AsyncRead;
use tokio::io::AsyncWrite;
use tokio::process::Child;
use tokio::process::Command;
use tokio::sync::mpsc;
use tokio::task::JoinHandle;
use tokio_util::sync::CancellationToken;

use crate::protocol::HostError;
use crate::protocol::HostToWorker;
use crate::protocol::WorkerToHost;
use crate::protocol::read_frame;
use crate::protocol::write_frame;

const IN_PROCESS_BUFFER: usize = 1 << 20;

#[derive(Clone, Debug)]
pub enum Launcher {
    /// `her code worker`. Used when this process is the her binary.
    Process { program: PathBuf, args: Vec<String> },
    /// Same isolate, no child process. Kernel tests are not the `her` binary.
    InProcess,
}

impl Launcher {
    pub fn for_this_process() -> Self {
        if std::env::var_os("HER_CODE_INPROCESS").is_some() {
            return Self::InProcess;
        }
        let program = std::env::current_exe().unwrap_or_else(|_| PathBuf::from("her"));
        let name = program.file_name().and_then(|n| n.to_str()).unwrap_or("");
        // 测试二进制叫 code_mode-… / kernel-…，不能再把自己当成 worker 拉起来。
        let stem = name.trim_end_matches(".exe");
        if stem != "her" && !stem.starts_with("her-") {
            return Self::InProcess;
        }
        Self::Process {
            program,
            args: vec!["code".into(), "worker".into()],
        }
    }
}

#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct ExecOutput {
    pub texts: Vec<String>,
    pub return_value: Option<String>,
    pub error: Option<String>,
}

#[derive(Debug, thiserror::Error)]
pub enum CodeError {
    #[error("cannot start code worker: {0}")]
    Start(String),
    #[error("code worker stopped unexpectedly: {0}")]
    Died(String),
    #[error("run_code timed out after {0}s")]
    Timeout(u64),
    #[error("run_code was cancelled")]
    Cancelled,
}

struct Running {
    write_tx: mpsc::UnboundedSender<HostToWorker>,
    read_rx: mpsc::UnboundedReceiver<WorkerToHost>,
    writer_task: JoinHandle<()>,
    reader_task: JoinHandle<()>,
    child: Option<Child>,
    in_process: Option<JoinHandle<()>>,
}

impl Drop for Running {
    fn drop(&mut self) {
        self.writer_task.abort();
        self.reader_task.abort();
        if let Some(handle) = &self.in_process {
            handle.abort();
        }
        if let Some(child) = &mut self.child {
            let _ = child.start_kill();
        }
    }
}

/// One live script. The caller answers host calls itself, so those answers can borrow the session.
pub struct ScriptRun {
    running: Running,
}

pub enum Incoming {
    Call {
        call_id: u64,
        method: String,
        params: Value,
    },
    Text(String),
    Done {
        value: Option<String>,
        error: Option<String>,
    },
}

impl ScriptRun {
    pub async fn start(
        launcher: &Launcher,
        code: &str,
        timeout: Duration,
    ) -> Result<Self, CodeError> {
        let running = spawn(launcher)?;
        let timeout_ms = timeout.as_millis().clamp(10, u128::from(u64::MAX)) as u64;
        running
            .write_tx
            .send(HostToWorker::Exec {
                id: 1,
                code: code.to_string(),
                timeout_ms,
            })
            .map_err(|_| CodeError::Died("worker stdin closed immediately".into()))?;
        Ok(Self { running })
    }

    /// Waits for the next frame. `left` is the script budget and is not charged for time the
    /// caller spends answering a call.
    pub async fn next(
        &mut self,
        left: &mut Duration,
        cancel: &CancellationToken,
    ) -> Result<Incoming, CodeError> {
        let slice = tokio::time::Instant::now() + *left;
        let started = tokio::time::Instant::now();
        let msg = tokio::select! {
            _ = cancel.cancelled() => return Err(CodeError::Cancelled),
            _ = tokio::time::sleep_until(slice) => return Err(CodeError::Timeout(left.as_millis().div_ceil(1000) as u64)),
            msg = self.running.read_rx.recv() => msg,
        };
        *left = left.saturating_sub(started.elapsed());
        let Some(msg) = msg else {
            return Err(CodeError::Died("worker exited before finishing".into()));
        };
        Ok(match msg {
            WorkerToHost::HostCall {
                call_id,
                method,
                params,
            } => Incoming::Call {
                call_id,
                method,
                params,
            },
            WorkerToHost::OutputText { text } => Incoming::Text(text),
            WorkerToHost::ExecDone { value, error, .. } => Incoming::Done {
                value,
                error: error.map(|e| e.message),
            },
        })
    }

    pub fn respond(&self, call_id: u64, result: Result<Value, HostError>) {
        let resp = match result {
            Ok(result) => HostToWorker::HostResponse {
                call_id,
                result: Some(result),
                error: None,
            },
            Err(err) => HostToWorker::HostResponse {
                call_id,
                result: None,
                error: Some(err),
            },
        };
        let _ = self.running.write_tx.send(resp);
    }
}

/// One script, then the worker is dropped. Nothing from it survives into the next script.
pub async fn run_once(
    launcher: &Launcher,
    code: &str,
    timeout: Duration,
    cancel: &CancellationToken,
    mut on_call: impl AsyncFnMut(String, Value) -> Result<Value, HostError>,
) -> Result<ExecOutput, CodeError> {
    let mut running = spawn(launcher)?;
    let timeout_ms = timeout.as_millis().clamp(10, u128::from(u64::MAX)) as u64;
    running
        .write_tx
        .send(HostToWorker::Exec {
            id: 1,
            code: code.to_string(),
            timeout_ms,
        })
        .map_err(|_| CodeError::Died("worker stdin closed immediately".into()))?;

    let mut output = ExecOutput::default();
    // 审批等待不计入脚本超时。
    let mut left = Duration::from_millis(timeout_ms.saturating_add(500));
    let outcome = loop {
        let slice = tokio::time::Instant::now() + left;
        let started = tokio::time::Instant::now();
        tokio::select! {
            _ = cancel.cancelled() => break Err(CodeError::Cancelled),
            _ = tokio::time::sleep_until(slice) => break Err(CodeError::Timeout(timeout_ms.div_ceil(1000))),
            msg = running.read_rx.recv() => {
                left = left.saturating_sub(started.elapsed());
                let Some(msg) = msg else {
                    break Err(CodeError::Died("worker exited before finishing".into()));
                };
                match msg {
                    WorkerToHost::HostCall { call_id, method, params } => {
                        let resp = match on_call(method, params).await {
                            Ok(result) => HostToWorker::HostResponse { call_id, result: Some(result), error: None },
                            Err(err) => HostToWorker::HostResponse { call_id, result: None, error: Some(err) },
                        };
                        if running.write_tx.send(resp).is_err() {
                            break Err(CodeError::Died("worker stdin closed during a host call".into()));
                        }
                    }
                    WorkerToHost::OutputText { text } => output.texts.push(text),
                    WorkerToHost::ExecDone { id: 1, value, error } => {
                        output.return_value = value;
                        output.error = error.map(|e| e.message);
                        break Ok(());
                    }
                    WorkerToHost::ExecDone { .. } => {}
                }
            }
        }
    };
    outcome?;
    Ok(output)
}

fn spawn(launcher: &Launcher) -> Result<Running, CodeError> {
    match launcher {
        Launcher::Process { program, args } => {
            let mut child = Command::new(program)
                .args(args)
                .stdin(Stdio::piped())
                .stdout(Stdio::piped())
                .stderr(Stdio::null())
                .kill_on_drop(true)
                .spawn()
                .map_err(|e| {
                    CodeError::Start(format!("{} {}: {e}", program.display(), args.join(" ")))
                })?;
            let stdin = child
                .stdin
                .take()
                .ok_or_else(|| CodeError::Start("worker stdin unavailable".into()))?;
            let stdout = child
                .stdout
                .take()
                .ok_or_else(|| CodeError::Start("worker stdout unavailable".into()))?;
            Ok(wire(stdout, stdin, Some(child), None))
        }
        Launcher::InProcess => {
            let (host_side, worker_side) = tokio::io::duplex(IN_PROCESS_BUFFER);
            let (host_read, host_write) = tokio::io::split(host_side);
            let (worker_read, worker_write) = tokio::io::split(worker_side);
            let task = tokio::spawn(async move {
                let _ = crate::runtime::run_worker(worker_read, worker_write).await;
            });
            Ok(wire(host_read, host_write, None, Some(task)))
        }
    }
}

fn wire<R, W>(
    mut reader: R,
    mut writer: W,
    child: Option<Child>,
    in_process: Option<JoinHandle<()>>,
) -> Running
where
    R: AsyncRead + Send + Unpin + 'static,
    W: AsyncWrite + Send + Unpin + 'static,
{
    let (write_tx, mut write_rx) = mpsc::unbounded_channel::<HostToWorker>();
    let writer_task = tokio::spawn(async move {
        while let Some(msg) = write_rx.recv().await {
            if write_frame(&mut writer, &msg).await.is_err() {
                break;
            }
        }
    });
    let (read_tx, read_rx) = mpsc::unbounded_channel::<WorkerToHost>();
    let reader_task = tokio::spawn(async move {
        while let Ok(Some(msg)) = read_frame::<_, WorkerToHost>(&mut reader).await {
            if read_tx.send(msg).is_err() {
                break;
            }
        }
    });
    Running {
        write_tx,
        read_rx,
        writer_task,
        reader_task,
        child,
        in_process,
    }
}
