//! run_code：工具是否出现、结果只留脚本输出、超时、次数、禁止递归、审批暂停、自动批准、降级。

use her_core::Config;
use her_core::HerHome;
use her_core::JsonlStore;
use her_core::Kernel;
use her_core::KernelDeps;
use her_core::StartOptions;
use her_llm::Catalog;
use her_llm::ErrorKind;
use her_llm::Message;
use her_llm::ModelRegistry;
use her_llm::RegistryOptions;
use her_llm::RetryPolicy;
use her_llm::ThinkingLevel;
use her_llm::UserContent;
use her_llm::api::scripted::Script;
use her_llm::api::scripted::ScriptedApi;
use her_llm::catalog::ModelToml;
use her_protocol::ApprovalDecision;
use her_protocol::Event;
use her_protocol::EventMsg;
use her_protocol::FallbackModel;
use her_protocol::Op;
use her_protocol::PermissionMode;
use her_tools::BashTool;
use her_tools::LocalEnvironment;
use her_tools::builtin_registry;
use serde_json::json;
use std::path::PathBuf;
use std::sync::Arc;
use std::time::Duration;
use std::time::Instant;

struct Harness {
    kernel: Kernel,
    api: Arc<ScriptedApi>,
    work: PathBuf,
    _dir: tempfile::TempDir,
}

async fn start(mode: PermissionMode, interactive: bool, scripts: Vec<Script>) -> Harness {
    start_models(mode, interactive, scripts, vec![ScriptedApi::entry()]).await
}

async fn start_models(
    mode: PermissionMode,
    interactive: bool,
    scripts: Vec<Script>,
    models: Vec<ModelToml>,
) -> Harness {
    let dir = tempfile::tempdir().unwrap();
    let work = dir.path().join("work");
    std::fs::create_dir_all(&work).unwrap();
    let home = HerHome::new(dir.path().join("home"));
    home.ensure().unwrap();
    let api = ScriptedApi::new();
    for script in scripts {
        api.push(script);
    }
    // 测试不重试模型错误，否则一次 Timeout 会在默认窗口里空转很久。超时仍然计入降级。
    let mut registry = ModelRegistry::new(
        Catalog::default(),
        RegistryOptions {
            retry: RetryPolicy {
                max_retries: Some(0),
                ..RetryPolicy::default()
            },
            ..RegistryOptions::default()
        },
    );
    registry.register_api(api.clone());
    registry.insert_provider(ScriptedApi::provider_with(models));
    let deps = KernelDeps {
        llm: Arc::new(registry),
        tools: Arc::new(builtin_registry(BashTool::default())),
        env: Arc::new(LocalEnvironment::new(work.clone())),
        store: Arc::new(JsonlStore::new(home.sessions_dir())),
        hooks: vec![],
        mcp_servers: Vec::new(),
        browser_pool: None,
        docs: None,
        decks: None,
        words: None,
        routines: None,
        connectors: None,
        mesh: None,
    };
    let kernel = Kernel::start(
        StartOptions {
            model: "test/scripted".into(),
            thinking: ThinkingLevel::Off,
            permission_mode: mode,
            cwd: work.clone(),
            home,
            config: Arc::new(Config::default()),
            project_root: None,
            trusted: false,
            interactive_approvals: interactive,
            bot: None,
        },
        deps,
    )
    .await
    .unwrap();
    Harness {
        kernel,
        api,
        work,
        _dir: dir,
    }
}

fn prompt(text: &str) -> Vec<UserContent> {
    vec![UserContent::Text { text: text.into() }]
}

fn tool_names(h: &Harness, n: usize) -> Vec<String> {
    h.api.requests()[n]
        .tools
        .iter()
        .map(|t| t.name.clone())
        .collect()
}

fn tool_texts(h: &Harness, n: usize) -> Vec<String> {
    h.api.requests()[n]
        .messages
        .iter()
        .filter_map(|m| match m {
            Message::ToolResult(r) => Some(r.text_content()),
            _ => None,
        })
        .collect()
}

async fn enable(h: &Harness, max_calls: u32, models: &[&str]) {
    h.kernel
        .submit(Op::SetCodeMode {
            enabled: true,
            max_calls,
            models: models.iter().map(|m| (*m).to_string()).collect(),
        })
        .await
        .unwrap();
}

async fn until(kernel: &mut Kernel, stop: impl Fn(&EventMsg) -> bool) -> Vec<Event> {
    let mut events = Vec::new();
    let deadline = Instant::now() + Duration::from_secs(20);
    loop {
        let remaining = deadline.saturating_duration_since(Instant::now());
        let event = tokio::time::timeout(remaining, kernel.next_event())
            .await
            .expect("timed out waiting for an event")
            .expect("session closed");
        let done = stop(&event.msg);
        events.push(event);
        if done {
            return events;
        }
    }
}

fn code(body: &str) -> serde_json::Value {
    json!({ "code": body })
}

#[tokio::test]
async fn run_code_stays_hidden_until_the_model_is_opted_in() {
    let mut h = start(PermissionMode::Manual, true, vec![Script::text("hi")]).await;
    h.kernel.run(prompt("hello")).await.unwrap();
    assert!(!tool_names(&h, 0).iter().any(|n| n == "run_code"));

    let mut h = start(PermissionMode::Manual, true, vec![Script::text("hi")]).await;
    enable(&h, 10, &["test/other"]).await;
    h.kernel.run(prompt("hello")).await.unwrap();
    assert!(
        !tool_names(&h, 0).iter().any(|n| n == "run_code"),
        "a model that was not checked does not see it"
    );
}

#[tokio::test]
async fn the_model_sees_only_the_script_result() {
    let script = r#"
        const body = await tools.read({ path: "secret.txt" });
        if (String(body).indexOf("SECRET-NEEDLE") < 0) throw new Error("read missed the file");
        return "chars=" + String(body).length;
    "#;
    let mut h = start(
        PermissionMode::Manual,
        true,
        vec![
            Script::tool_call("c1", "run_code", code(script)),
            Script::text("done"),
        ],
    )
    .await;
    std::fs::write(h.work.join("secret.txt"), "SECRET-NEEDLE").unwrap();
    enable(&h, 10, &["test/scripted"]).await;
    let result = h.kernel.run(prompt("read it in code")).await.unwrap();
    assert!(tool_names(&h, 0).iter().any(|n| n == "run_code"));
    let seen = tool_texts(&h, 1);
    assert_eq!(seen.len(), 1, "{seen:?}");
    assert!(seen[0].starts_with("chars="), "{seen:?}");
    assert!(
        !seen[0].contains("SECRET-NEEDLE"),
        "the file body must not go back to the model"
    );
    let inner = result.events.iter().any(|e| {
        matches!(&e.msg, EventMsg::ToolStarted { name, parent_call_id, .. } if name == "read" && parent_call_id.is_some())
    });
    assert!(inner, "the log stream carries the inner read");
    let chat_results = result.events.iter().filter(|e| {
        matches!(&e.msg, EventMsg::ToolCompleted { parent_call_id: None, result, .. } if result.tool_name == "run_code")
    }).count();
    assert_eq!(chat_results, 1);
}

#[tokio::test]
async fn search_does_not_count_and_the_call_limit_aborts() {
    let mut h = start(
        PermissionMode::Manual,
        true,
        vec![
            Script::tool_call(
                "c1",
                "run_code",
                code(r#"const found = await searchTools("read", 5); await tools.read({ path: "secret.txt" }); return found[0].name;"#),
            ),
            Script::text("ok"),
        ],
    )
    .await;
    std::fs::write(h.work.join("secret.txt"), "x").unwrap();
    enable(&h, 1, &["test/scripted"]).await;
    h.kernel.run(prompt("search then read")).await.unwrap();
    assert_eq!(tool_texts(&h, 1), vec!["read".to_string()]);

    let mut h = start(
        PermissionMode::Manual,
        true,
        vec![
            Script::tool_call(
                "c1",
                "run_code",
                code(r#"await tools.read({ path: "secret.txt" }); await tools.read({ path: "secret.txt" }); await tools.read({ path: "secret.txt" }); return "nope";"#),
            ),
            Script::text("ok"),
        ],
    )
    .await;
    std::fs::write(h.work.join("secret.txt"), "x").unwrap();
    enable(&h, 2, &["test/scripted"]).await;
    h.kernel.run(prompt("too many")).await.unwrap();
    let seen = tool_texts(&h, 1);
    assert!(seen[0].contains("tool call limit of 2"), "{seen:?}");
    assert!(!seen[0].contains("nope"));
}

#[tokio::test]
async fn a_script_cannot_call_run_code_or_run_forever() {
    let mut h = start(
        PermissionMode::Manual,
        true,
        vec![
            Script::tool_call(
                "c1",
                "run_code",
                code(r#"await tools.run_code({ code: "return 1" }); return "nope";"#),
            ),
            Script::text("ok"),
        ],
    )
    .await;
    enable(&h, 10, &["test/scripted"]).await;
    h.kernel.run(prompt("recurse")).await.unwrap();
    assert!(
        tool_texts(&h, 1)[0].contains("cannot call itself"),
        "{:?}",
        tool_texts(&h, 1)
    );

    let mut h = start(
        PermissionMode::Manual,
        true,
        vec![
            Script::tool_call(
                "c1",
                "run_code",
                json!({ "code": "while (true) {}", "timeout": 1 }),
            ),
            Script::text("ok"),
        ],
    )
    .await;
    enable(&h, 10, &["test/scripted"]).await;
    h.kernel.run(prompt("spin")).await.unwrap();
    assert!(
        tool_texts(&h, 1)[0].contains("timed out"),
        "{:?}",
        tool_texts(&h, 1)
    );
}

#[tokio::test]
async fn approval_pauses_the_script_and_auto_mode_does_not_ask() {
    let body = r#"await tools.write({ path: "out.txt", content: "from-script" }); return "wrote";"#;
    let mut h = start(
        PermissionMode::Manual,
        true,
        vec![
            Script::tool_call("c1", "run_code", code(body)),
            Script::text("ok"),
        ],
    )
    .await;
    enable(&h, 10, &["test/scripted"]).await;
    h.kernel.submit(Op::prompt("write")).await.unwrap();
    let events = until(
        &mut h.kernel,
        |m| matches!(m, EventMsg::ApprovalRequested { name, .. } if name == "write"),
    )
    .await;
    let EventMsg::ApprovalRequested {
        call_id,
        parent_call_id,
        ..
    } = &events.last().unwrap().msg
    else {
        panic!("not an approval");
    };
    assert!(
        parent_call_id.is_some(),
        "the approval belongs to the script"
    );
    h.kernel
        .submit(Op::Approval {
            call_id: call_id.clone(),
            decision: ApprovalDecision::Approve,
        })
        .await
        .unwrap();
    until(&mut h.kernel, |m| {
        matches!(m, EventMsg::TaskCompleted { .. })
    })
    .await;
    assert_eq!(
        std::fs::read_to_string(h.work.join("out.txt")).unwrap(),
        "from-script"
    );
    assert_eq!(tool_texts(&h, 1), vec!["wrote".to_string()]);

    let mut h = start(
        PermissionMode::AcceptEdits,
        true,
        vec![
            Script::tool_call("c1", "run_code", code(body)),
            Script::text("ok"),
        ],
    )
    .await;
    enable(&h, 10, &["test/scripted"]).await;
    let result = h.kernel.run(prompt("write")).await.unwrap();
    assert!(
        !result
            .events
            .iter()
            .any(|e| matches!(e.msg, EventMsg::ApprovalRequested { .. }))
    );
    assert_eq!(
        std::fs::read_to_string(h.work.join("out.txt")).unwrap(),
        "from-script"
    );
}

#[tokio::test]
async fn a_non_interactive_ask_fails_inside_the_script() {
    let mut h = start(
        PermissionMode::Manual,
        false,
        vec![
            Script::tool_call(
                "c1",
                "run_code",
                code(r#"try { await tools.write({ path: "nope.txt", content: "x" }); return "wrote"; } catch (e) { return e.message; }"#),
            ),
            Script::text("ok"),
        ],
    )
    .await;
    enable(&h, 10, &["test/scripted"]).await;
    h.kernel.run(prompt("write")).await.unwrap();
    let seen = tool_texts(&h, 1);
    assert!(seen[0].contains("needs approval"), "{seen:?}");
    assert!(!h.work.join("nope.txt").exists());
}

#[tokio::test]
async fn script_errors_do_not_fail_over_and_a_fallback_loses_run_code() {
    let boom = Script::tool_call("c", "run_code", code("throw new Error('boom')"));
    let mut h = start(
        PermissionMode::Manual,
        true,
        vec![boom.clone(), boom.clone(), boom, Script::text("still-here")],
    )
    .await;
    enable(&h, 10, &["test/scripted"]).await;
    let result = h.kernel.run(prompt("fail the scripts")).await.unwrap();
    assert!(
        !result
            .events
            .iter()
            .any(|e| matches!(e.msg, EventMsg::ModelFailover { .. })),
        "a script error is not a failed model call"
    );
    assert!(tool_names(&h, 0).iter().any(|n| n == "run_code"));

    let plain = ModelToml {
        name: Some("Plain".into()),
        context_window: Some(128_000),
        max_output_tokens: Some(8_192),
        ..ModelToml::new("plain")
    };
    let mut h = start_models(
        PermissionMode::Manual,
        true,
        vec![Script::fail(ErrorKind::Timeout, "down"), Script::text("ok")],
        vec![ScriptedApi::entry(), plain],
    )
    .await;
    enable(&h, 10, &["test/scripted"]).await;
    h.kernel
        .submit(Op::SetFallbacks {
            models: vec![FallbackModel {
                model: "test/plain".into(),
                thinking: ThinkingLevel::Off,
            }],
            threshold: Some(1),
            cooldown_secs: Some(60),
        })
        .await
        .unwrap();
    let result = h.kernel.run(prompt("please fail over")).await.unwrap();
    assert!(
        result
            .events
            .iter()
            .any(|e| matches!(e.msg, EventMsg::ModelFailover { .. }))
    );
    let calls = h.api.calls();
    assert!(
        calls.len() >= 2,
        "{:?}",
        calls.iter().map(|c| c.model.clone()).collect::<Vec<_>>()
    );
    assert!(calls[0].context.tools.iter().any(|t| t.name == "run_code"));
    assert_eq!(calls[1].model, "test/plain");
    assert!(!calls[1].context.tools.iter().any(|t| t.name == "run_code"));
}

#[tokio::test]
async fn the_script_has_no_host_io() {
    let mut h = start(
        PermissionMode::Manual,
        true,
        vec![
            Script::tool_call(
                "c1",
                "run_code",
                code(
                    r#"const names = ["require","process","fs","fetch","XMLHttpRequest","os","std","Deno","Bun"];
                       const found = names.filter((n) => globalThis[n] !== undefined);
                       if (found.length) throw new Error("escaped " + found.join(","));
                       return "sandboxed";"#,
                ),
            ),
            Script::text("ok"),
        ],
    )
    .await;
    enable(&h, 10, &["test/scripted"]).await;
    h.kernel.run(prompt("escape")).await.unwrap();
    assert_eq!(tool_texts(&h, 1), vec!["sandboxed".to_string()]);
}
