//! Isolated JavaScript for `run_code`. The worker has no filesystem and no network; every
//! tool call is a host frame the kernel approves with the same rules as a normal call.

mod client;
mod protocol;
mod runtime;

pub use client::CodeError;
pub use client::ExecOutput;
pub use client::Incoming;
pub use client::Launcher;
pub use client::ScriptRun;
pub use client::run_once;
pub use protocol::HostError;
pub use runtime::run_stdio_worker;

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;
    use tokio_util::sync::CancellationToken;

    async fn run(code: &str, timeout_ms: u64) -> Result<ExecOutput, CodeError> {
        let cancel = CancellationToken::new();
        run_once(
            &Launcher::InProcess,
            code,
            std::time::Duration::from_millis(timeout_ms),
            &cancel,
            async |method, params| Ok(json!({ "method": method, "params": params })),
        )
        .await
    }

    #[tokio::test]
    async fn sandbox_has_no_host_io() {
        let out = run(
            r#"
            const names = ["require", "process", "fs", "fetch", "XMLHttpRequest", "os", "std", "Deno", "Bun", "document"];
            const found = names.filter((n) => globalThis[n] !== undefined);
            if (found.length) throw new Error("escaped " + found.join(","));
            return "sandboxed";
            "#,
            5_000,
        )
        .await
        .unwrap();
        assert_eq!(out.return_value.as_deref(), Some("sandboxed"));
        assert!(out.error.is_none(), "{out:?}");
    }

    #[tokio::test]
    async fn tool_call_reaches_the_host_and_return_is_the_result() {
        let cancel = CancellationToken::new();
        let out = run_once(
            &Launcher::InProcess,
            r#"
            const echo = await tools.read({ path: "a.txt" });
            text("via-text");
            return "got " + echo;
            "#,
            std::time::Duration::from_secs(5),
            &cancel,
            async |method, params| {
                assert_eq!(method, "tool");
                assert_eq!(params["name"], "read");
                Ok(json!("read"))
            },
        )
        .await
        .unwrap();
        assert_eq!(out.texts, vec!["via-text".to_string()]);
        assert_eq!(out.return_value.as_deref(), Some("got read"));
    }

    #[tokio::test]
    async fn a_busy_loop_times_out() {
        match run("while (true) {}", 400).await {
            Ok(out) => assert!(
                out.error.as_deref().unwrap_or("").contains("timed out"),
                "{out:?}"
            ),
            Err(err) => assert!(err.to_string().contains("timed out"), "{err}"),
        }
    }

    #[tokio::test]
    async fn call_limit_stops_the_script_even_if_caught() {
        let cancel = CancellationToken::new();
        let out = run_once(
            &Launcher::InProcess,
            r#"
            try { await tools.read({ path: "a" }); } catch (e) { text("caught " + e.message); }
            try { await tools.read({ path: "b" }); } catch (e) { text("again"); }
            return "should-not-finish";
            "#,
            std::time::Duration::from_secs(5),
            &cancel,
            async |_method, _params| Err(HostError::limit(1)),
        )
        .await
        .unwrap();
        assert!(
            out.error
                .as_deref()
                .unwrap_or("")
                .contains("tool call limit"),
            "{out:?}"
        );
        assert_ne!(out.return_value.as_deref(), Some("should-not-finish"));
    }
}
