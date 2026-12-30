//! 触发任务的检查脚本约定：间隔、跳变/直接触发，以及脚本出错时的重试。
//! 与定时任务（cron）完全分开。

use serde_json::Value;
use std::path::Path;
use std::process::Stdio;
use std::time::Duration;
use tokio::io::AsyncReadExt;
use tokio::process::Command;
use tokio::time::timeout;

/// 最短轮询间隔，避免把机器打满。
pub const MIN_INTERVAL_SECS: u64 = 5;
/// 最长一天。
pub const MAX_INTERVAL_SECS: u64 = 86_400;
pub const DEFAULT_INTERVAL_SECS: u64 = 60;
/// 界面默认重试 2 次。0 仍是合法值，表示不重试，所以创建时不能把 0 改成这个默认。
#[allow(
    dead_code,
    reason = "desktop and docs default; 0 is a valid stored retry count"
)]
pub const DEFAULT_RETRIES: u32 = 2;
pub const MAX_RETRIES: u32 = 10;
/// 单次检查脚本超时。
pub const CHECK_TIMEOUT: Duration = Duration::from_secs(30);
/// 两次重试之间稍等，给瞬时故障一点恢复时间。
const RETRY_PAUSE: Duration = Duration::from_millis(200);
const OUTPUT_CAP: usize = 8_192;

/// 跳变触发：只在未触发→触发时开火。直接触发：条件成立就开火。
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum TriggerMode {
    Edge,
    Direct,
}

impl TriggerMode {
    pub fn as_str(self) -> &'static str {
        match self {
            TriggerMode::Edge => "edge",
            TriggerMode::Direct => "direct",
        }
    }

    pub fn parse(text: &str) -> Result<Self, String> {
        match text.trim() {
            "edge" | "transition" => Ok(TriggerMode::Edge),
            "direct" | "level" => Ok(TriggerMode::Direct),
            other => Err(format!(
                "trigger mode must be edge or direct, not {other:?}"
            )),
        }
    }
}

/// 一次检查的三种结果：命中、未命中、执行出错。只有出错才走重试。
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum CheckVerdict {
    Matched { output: String },
    Unmatched { output: String },
    Error { message: String },
}

/// 读间隔：纯数字当秒，或 `30s` / `5m` / `1h`。
pub fn parse_interval(text: &str) -> Result<u64, String> {
    let raw = text.trim().to_ascii_lowercase();
    if raw.is_empty() {
        return Err("interval is empty".into());
    }
    let (digits, unit) = split_interval(&raw)?;
    let n: u64 = digits
        .parse()
        .map_err(|_| format!("interval {text:?} is not a number"))?;
    let secs = match unit {
        "" | "s" | "sec" | "secs" | "second" | "seconds" => n,
        "m" | "min" | "mins" | "minute" | "minutes" => n.saturating_mul(60),
        "h" | "hr" | "hrs" | "hour" | "hours" => n.saturating_mul(3600),
        other => return Err(format!("unknown interval unit {other:?}: use s, m or h")),
    };
    if secs < MIN_INTERVAL_SECS {
        return Err(format!(
            "interval must be at least {MIN_INTERVAL_SECS} seconds"
        ));
    }
    if secs > MAX_INTERVAL_SECS {
        return Err(format!(
            "interval must be at most {MAX_INTERVAL_SECS} seconds"
        ));
    }
    Ok(secs)
}

fn split_interval(raw: &str) -> Result<(&str, &str), String> {
    let split = raw.find(|c: char| !c.is_ascii_digit()).unwrap_or(raw.len());
    if split == 0 {
        return Err(format!("interval {raw:?} must start with a number"));
    }
    Ok((&raw[..split], raw[split..].trim()))
}

pub fn parse_retries(n: u32) -> Result<u32, String> {
    if n > MAX_RETRIES {
        Err(format!("retries must be at most {MAX_RETRIES}"))
    } else {
        Ok(n)
    }
}

/// 是否该叫醒 Her。
/// 直接触发：本次命中就开火。
/// 跳变触发：本次命中，且上一次成功检查未命中（或还从未成功检查过）。
pub fn should_fire(mode: TriggerMode, last_matched: Option<bool>, matched: bool) -> bool {
    if !matched {
        return false;
    }
    match mode {
        TriggerMode::Direct => true,
        TriggerMode::Edge => last_matched != Some(true),
    }
}

/// 按退出码区分命中 / 未命中 / 出错。stdout 若是 `{"triggered": bool}` 则以其为准（仍要求退出码 0）。
pub fn interpret(code: Option<i32>, stdout: &str, stderr: &str) -> CheckVerdict {
    let output = clip(stdout);
    match code {
        Some(0) => {
            if let Some(triggered) = json_triggered(stdout) {
                if triggered {
                    CheckVerdict::Matched {
                        output: json_output(stdout).unwrap_or(output),
                    }
                } else {
                    CheckVerdict::Unmatched {
                        output: json_output(stdout).unwrap_or(output),
                    }
                }
            } else {
                CheckVerdict::Matched { output }
            }
        }
        Some(1) => CheckVerdict::Unmatched { output },
        Some(code) => CheckVerdict::Error {
            message: clip(&format!("exit {code}: {}", first_line(stderr, stdout))),
        },
        None => CheckVerdict::Error {
            message: "the check script was killed".into(),
        },
    }
}

fn json_triggered(stdout: &str) -> Option<bool> {
    let value: Value = serde_json::from_str(stdout.trim()).ok()?;
    value.get("triggered")?.as_bool()
}

fn json_output(stdout: &str) -> Option<String> {
    let value: Value = serde_json::from_str(stdout.trim()).ok()?;
    value.get("output").and_then(Value::as_str).map(clip)
}

fn first_line<'a>(stderr: &'a str, stdout: &'a str) -> &'a str {
    stderr
        .lines()
        .chain(stdout.lines())
        .map(str::trim)
        .find(|l| !l.is_empty())
        .unwrap_or("no output")
}

fn clip(text: &str) -> String {
    let text = text.trim();
    match text.char_indices().nth(OUTPUT_CAP) {
        Some((end, _)) => format!("{}…", &text[..end]),
        None => text.to_string(),
    }
}

/// 在 `cwd` 里跑检查脚本。Windows 走系统 shell，其余走 bash/sh。
pub async fn run_script(script: &str, cwd: &Path) -> CheckVerdict {
    if script.trim().is_empty() {
        return CheckVerdict::Error {
            message: "the check script is empty".into(),
        };
    }
    let _ = std::fs::create_dir_all(cwd);
    let mut cmd = shell_command(script);
    cmd.current_dir(cwd)
        .stdin(Stdio::null())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .kill_on_drop(true);
    let mut child = match cmd.spawn() {
        Ok(child) => child,
        Err(err) => {
            return CheckVerdict::Error {
                message: format!("cannot start the check script: {err}"),
            };
        }
    };
    let mut stdout = child.stdout.take();
    let mut stderr = child.stderr.take();
    let waited = timeout(CHECK_TIMEOUT, async {
        let mut out = Vec::new();
        let mut err = Vec::new();
        if let Some(pipe) = stdout.as_mut() {
            let _ = pipe.read_to_end(&mut out).await;
        }
        if let Some(pipe) = stderr.as_mut() {
            let _ = pipe.read_to_end(&mut err).await;
        }
        let status = child.wait().await;
        (status, out, err)
    })
    .await;
    match waited {
        Ok((Ok(status), out, err)) => interpret(
            status.code(),
            &String::from_utf8_lossy(&out),
            &String::from_utf8_lossy(&err),
        ),
        Ok((Err(err), _, _)) => CheckVerdict::Error {
            message: format!("cannot wait for the check script: {err}"),
        },
        Err(_) => {
            let _ = child.start_kill();
            CheckVerdict::Error {
                message: format!(
                    "the check script timed out after {}s",
                    CHECK_TIMEOUT.as_secs()
                ),
            }
        }
    }
}

fn shell_command(script: &str) -> Command {
    #[cfg(windows)]
    {
        let mut cmd = Command::new("cmd");
        cmd.args(["/C", script]);
        cmd
    }
    #[cfg(not(windows))]
    {
        let shell = if Path::new("/bin/bash").exists() {
            "/bin/bash"
        } else {
            "/bin/sh"
        };
        let mut cmd = Command::new(shell);
        cmd.args(["-c", script]);
        cmd
    }
}

/// 出错才重试。`retries` 是额外次数：0 表示失败即记录。
pub async fn run_with_retries(script: &str, cwd: &Path, retries: u32) -> (CheckVerdict, u32) {
    run_with_retries_by(retries, || run_script(script, cwd)).await
}

/// 可注入的重试循环，方便测试不真正起进程。
pub async fn run_with_retries_by<F, Fut>(retries: u32, mut run: F) -> (CheckVerdict, u32)
where
    F: FnMut() -> Fut,
    Fut: std::future::Future<Output = CheckVerdict>,
{
    let mut attempts = 0;
    loop {
        attempts += 1;
        let verdict = run().await;
        match verdict {
            CheckVerdict::Error { .. } if attempts <= retries => {
                tokio::time::sleep(RETRY_PAUSE).await;
            }
            other => return (other, attempts),
        }
    }
}

/// 把检查输出附到 Her 本轮说明后面。
pub fn prompt_with_output(prompt: &str, output: &str) -> String {
    let prompt = prompt.trim();
    let output = output.trim();
    if output.is_empty() {
        format!("{prompt}\n\nThe check script fired.")
    } else {
        format!("{prompt}\n\nThe check script fired. Output:\n{output}")
    }
}

pub fn when_text(interval_secs: u64, mode: TriggerMode) -> String {
    let every = if interval_secs.is_multiple_of(3600) {
        format!("every {}h", interval_secs / 3600)
    } else if interval_secs.is_multiple_of(60) {
        format!("every {}m", interval_secs / 60)
    } else {
        format!("every {interval_secs}s")
    };
    format!("{every} · {}", mode.as_str())
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::Arc;
    use std::sync::atomic::{AtomicU32, Ordering};

    #[test]
    fn interval_accepts_seconds_minutes_hours_and_plain_numbers() {
        assert_eq!(parse_interval("30").unwrap(), 30);
        assert_eq!(parse_interval("30s").unwrap(), 30);
        assert_eq!(parse_interval("5m").unwrap(), 300);
        assert_eq!(parse_interval("1h").unwrap(), 3600);
        assert_eq!(parse_interval(" 2 Minutes ").unwrap(), 120);
        assert!(parse_interval("4s").unwrap_err().contains("at least"));
        assert!(parse_interval("").is_err());
        assert!(parse_interval("soon").is_err());
        assert_eq!(DEFAULT_INTERVAL_SECS, 60);
        assert_eq!(DEFAULT_RETRIES, 2);
    }

    #[test]
    fn interpret_separates_match_unmatch_and_error() {
        assert_eq!(
            interpret(Some(0), "disk 91%\n", ""),
            CheckVerdict::Matched {
                output: "disk 91%".into()
            }
        );
        assert_eq!(
            interpret(Some(1), "ok", ""),
            CheckVerdict::Unmatched {
                output: "ok".into()
            }
        );
        match interpret(Some(2), "", "boom") {
            CheckVerdict::Error { message } => assert!(
                message.contains("exit 2") && message.contains("boom"),
                "{message}"
            ),
            other => panic!("{other:?}"),
        }
        assert_eq!(
            interpret(Some(0), r#"{"triggered":false,"output":"still quiet"}"#, ""),
            CheckVerdict::Unmatched {
                output: "still quiet".into()
            }
        );
        assert_eq!(
            interpret(Some(0), r#"{"triggered":true,"output":"price 290"}"#, ""),
            CheckVerdict::Matched {
                output: "price 290".into()
            }
        );
    }

    #[test]
    fn direct_mode_fires_every_time_the_condition_holds() {
        assert!(should_fire(TriggerMode::Direct, None, true));
        assert!(should_fire(TriggerMode::Direct, Some(true), true));
        assert!(should_fire(TriggerMode::Direct, Some(false), true));
        assert!(!should_fire(TriggerMode::Direct, Some(true), false));
    }

    #[test]
    fn edge_mode_fires_on_transition_stays_quiet_then_fires_after_reset() {
        // 从未检查过 → 命中：开火
        assert!(should_fire(TriggerMode::Edge, None, true));
        // 一直命中：不再开火
        assert!(!should_fire(TriggerMode::Edge, Some(true), true));
        // 回到未命中：不开火
        assert!(!should_fire(TriggerMode::Edge, Some(true), false));
        // 再次跳到命中：再开火
        assert!(should_fire(TriggerMode::Edge, Some(false), true));
    }

    #[tokio::test]
    async fn retries_recover_when_a_later_attempt_succeeds() {
        let n = Arc::new(AtomicU32::new(0));
        let (verdict, attempts) = run_with_retries_by(2, {
            let n = n.clone();
            move || {
                let n = n.clone();
                async move {
                    let i = n.fetch_add(1, Ordering::SeqCst);
                    if i < 2 {
                        CheckVerdict::Error {
                            message: format!("fail {i}"),
                        }
                    } else {
                        CheckVerdict::Matched {
                            output: "ok".into(),
                        }
                    }
                }
            }
        })
        .await;
        assert_eq!(attempts, 3);
        assert_eq!(
            verdict,
            CheckVerdict::Matched {
                output: "ok".into()
            }
        );
    }

    #[tokio::test]
    async fn retries_stop_after_the_configured_count() {
        let n = Arc::new(AtomicU32::new(0));
        let (verdict, attempts) = run_with_retries_by(2, {
            let n = n.clone();
            move || {
                let n = n.clone();
                async move {
                    n.fetch_add(1, Ordering::SeqCst);
                    CheckVerdict::Error {
                        message: "still down".into(),
                    }
                }
            }
        })
        .await;
        assert_eq!(attempts, 3, "first try plus 2 retries");
        match verdict {
            CheckVerdict::Error { message } => assert_eq!(message, "still down"),
            other => panic!("{other:?}"),
        }
    }

    #[tokio::test]
    async fn zero_retries_records_the_first_error() {
        let n = Arc::new(AtomicU32::new(0));
        let (_, attempts) = run_with_retries_by(0, {
            let n = n.clone();
            move || {
                let n = n.clone();
                async move {
                    n.fetch_add(1, Ordering::SeqCst);
                    CheckVerdict::Error {
                        message: "nope".into(),
                    }
                }
            }
        })
        .await;
        assert_eq!(attempts, 1);
        assert_eq!(n.load(Ordering::SeqCst), 1);
    }

    #[tokio::test]
    async fn unmatched_is_not_retried() {
        let n = Arc::new(AtomicU32::new(0));
        let (verdict, attempts) = run_with_retries_by(3, {
            let n = n.clone();
            move || {
                let n = n.clone();
                async move {
                    n.fetch_add(1, Ordering::SeqCst);
                    CheckVerdict::Unmatched {
                        output: "idle".into(),
                    }
                }
            }
        })
        .await;
        assert_eq!(attempts, 1);
        assert_eq!(
            verdict,
            CheckVerdict::Unmatched {
                output: "idle".into()
            }
        );
    }

    #[tokio::test]
    async fn a_real_script_uses_exit_codes() {
        let dir = tempfile::tempdir().unwrap();
        let matched = run_script("echo fired; exit 0", dir.path()).await;
        assert_eq!(
            matched,
            CheckVerdict::Matched {
                output: "fired".into()
            }
        );
        let idle = run_script("echo idle; exit 1", dir.path()).await;
        assert_eq!(
            idle,
            CheckVerdict::Unmatched {
                output: "idle".into()
            }
        );
        match run_script("echo bad >&2; exit 7", dir.path()).await {
            CheckVerdict::Error { message } => assert!(message.contains("exit 7"), "{message}"),
            other => panic!("{other:?}"),
        }
    }

    #[test]
    fn prompt_includes_script_output() {
        let text = prompt_with_output("Tell me if disk is high.", " / 91% ");
        assert!(text.contains("Tell me if disk is high."));
        assert!(text.contains("/ 91%"));
    }
}
