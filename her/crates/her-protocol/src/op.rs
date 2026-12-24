use her_llm::ThinkingLevel;
use her_llm::UserContent;
use schemars::JsonSchema;
use serde::Deserialize;
use serde::Serialize;
use std::fmt;
use std::str::FromStr;

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize, JsonSchema)]
#[serde(tag = "type", rename_all = "snake_case")]
pub enum Op {
    /// User input. Starts a task when the session is idle; queued by `mode` otherwise.
    Prompt {
        input: Vec<UserContent>,
        #[serde(default)]
        mode: PromptMode,
        /// Whether a leading `/name` is a command: a built-in one such as `/compact`, or a
        /// skill, whose instructions replace it. Front ends leave it out; messages between
        /// agents set false.
        #[serde(default = "yes", skip_serializing_if = "is_yes")]
        commands: bool,
        /// The input's id, given by the front end: the `message_id` it has once it joins the
        /// history. A prompt whose id the session knows already, in its history or its queues,
        /// is taken once: sent again, it changes nothing. At most 64 of
        /// `A-Z a-z 0-9 _ -`; left out, the kernel gives one.
        #[serde(default, skip_serializing_if = "Option::is_none")]
        id: Option<String>,
        /// Optional wall-clock budget for this prompt. The agent reserves time for a final
        /// answer. The caller remains responsible for enforcing a hard timeout.
        #[serde(default, skip_serializing_if = "Option::is_none")]
        time_budget_ms: Option<u64>,
    },
    /// Starts again from a message the user sent earlier: the running task stops, the
    /// conversation goes back to just before that message, and `input` takes its place. Nothing
    /// changes until this op: `session_rewound` says it happened, a `warning` with the code
    /// `resend_rejected` that it did not (docs/kernel/message-resend-design.md).
    Resend {
        /// The `message_id` of a user message on the current branch.
        message_id: String,
        input: Vec<UserContent>,
        /// As for `Prompt`.
        #[serde(default = "yes", skip_serializing_if = "is_yes")]
        commands: bool,
    },
    /// Continue from the current history (retry after a failure).
    Continue,
    Interrupt,
    /// Takes input that waits for the running task out of the queue: `input_withdrawn` says it
    /// went. Nothing happens once it has joined the history.
    Withdraw {
        id: String,
    },
    /// Moves waiting input to the other mode, at the end of it.
    Requeue {
        id: String,
        mode: PromptMode,
    },
    /// Ends the running step, the model's reply or its tool calls, so that waiting steering input
    /// joins the history now; the task goes on. Nothing happens when no steering input waits or
    /// an approval does.
    SteerNow,
    /// Stops one sub-agent's current task. It keeps its session and takes messages again; its
    /// report arrives as an interrupted one and does not wake the session.
    AgentInterrupt {
        /// The agent's id or name.
        agent: String,
    },
    Approval {
        call_id: String,
        decision: ApprovalDecision,
    },
    /// Answers what a sub-agent asks: its `approval_requested`, carried by an `agent_event`.
    AgentApproval {
        /// The agent's id.
        agent: String,
        call_id: String,
        decision: ApprovalDecision,
    },
    SetModel {
        model: String,
        #[serde(default, skip_serializing_if = "Option::is_none")]
        thinking: Option<ThinkingLevel>,
    },
    /// Replaces the ordered fallback models and the failover policy. The primary model stays
    /// whatever `set_model` last set. An empty `models` list means no fallback.
    SetFallbacks {
        models: Vec<FallbackModel>,
        /// Consecutive failed calls before a model is skipped. Absent keeps the current value.
        #[serde(default, skip_serializing_if = "Option::is_none")]
        threshold: Option<u32>,
        /// Seconds a failed-over model is skipped. Absent keeps the current value.
        #[serde(default, skip_serializing_if = "Option::is_none")]
        cooldown_secs: Option<u64>,
    },
    /// Turns code mode on or off for this session, and which models may see `run_code`.
    /// An older `her` rejects the variant; clients show the existing "update Her" message.
    SetCodeMode {
        enabled: bool,
        max_calls: u32,
        models: Vec<String>,
    },
    #[serde(alias = "set_approval_mode")]
    SetPermissionMode {
        mode: PermissionMode,
    },
    /// Names the session; recorded in its log, at any time.
    SetTitle {
        title: String,
    },
    /// Archives the session or brings it back; recorded in its log, at any time.
    SetArchived {
        archived: bool,
    },
    Compact,
    Shutdown,
}

impl Op {
    pub fn prompt(text: impl Into<String>) -> Self {
        Op::Prompt {
            input: vec![UserContent::Text { text: text.into() }],
            mode: PromptMode::Steer,
            commands: true,
            id: None,
            time_budget_ms: None,
        }
    }
}

/// Whether a front end's id for a prompt can be one: 1 to 64 of `A-Z a-z 0-9 _ -`.
pub fn valid_input_id(id: &str) -> bool {
    (1..=64).contains(&id.len()) && id.bytes().all(|b| b.is_ascii_alphanumeric() || b == b'_' || b == b'-')
}

fn yes() -> bool {
    true
}

/// Consecutive failed model calls before failover. Timeouts count. At least 1.
pub const DEFAULT_FAILOVER_THRESHOLD: u32 = 3;
/// How long a model is skipped after failover, in seconds (one hour).
pub const DEFAULT_FAILOVER_COOLDOWN_SECS: u64 = 3600;

fn default_failover_threshold() -> u32 {
    DEFAULT_FAILOVER_THRESHOLD
}

fn default_failover_cooldown_secs() -> u64 {
    DEFAULT_FAILOVER_COOLDOWN_SECS
}

/// One model Her may fall back to, with its own reasoning effort.
#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize, JsonSchema)]
pub struct FallbackModel {
    /// `provider/model`, the same ids `set_model` takes.
    pub model: String,
    pub thinking: ThinkingLevel,
}

/// Fallback models in failover order, and when to switch.
///
/// Absent on an old session: that session is a primary model with no fallbacks, threshold 3
/// and a one-hour cooldown (`migrate` in her-core).
#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize, JsonSchema)]
pub struct ModelFallbacks {
    /// Tried in order after the primary. Empty means the primary is the only model.
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub models: Vec<FallbackModel>,
    /// Consecutive failed calls (timeouts included) before this model is skipped.
    #[serde(default = "default_failover_threshold")]
    pub threshold: u32,
    /// Seconds the skipped model stays out, then it is tried again from the front of the chain.
    #[serde(default = "default_failover_cooldown_secs")]
    pub cooldown_secs: u64,
}

/// Default tool calls one `run_code` script may make.
pub const CODE_MAX_CALLS_DEFAULT: u32 = 10;
/// The settings screen warns above this. The script still runs.
pub const CODE_MAX_CALLS_WARN: u32 = 100;
/// Hard cap. Larger values from the client are clamped.
pub const CODE_MAX_CALLS_HARD: u32 = 1000;

fn default_code_max_calls() -> u32 {
    CODE_MAX_CALLS_DEFAULT
}

/// Whether scripts may call tools, which models may see `run_code`, and the call budget.
///
/// The master switch defaults off and no model is pre-selected. The per-run timeout is the
/// bash timeout (default and max); it is filled in when settings are sent so the UI can show it.
#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize, JsonSchema)]
pub struct CodeMode {
    #[serde(default)]
    pub enabled: bool,
    #[serde(default = "default_code_max_calls")]
    pub max_calls: u32,
    /// `provider/model` ids allowed to see `run_code`. Empty means none.
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub models: Vec<String>,
    /// Bash default timeout, in seconds. Display only; the client does not choose it.
    #[serde(default)]
    pub timeout_secs: u64,
    /// Bash maximum timeout, in seconds. Display only.
    #[serde(default)]
    pub timeout_max_secs: u64,
}

impl Default for CodeMode {
    fn default() -> Self {
        Self {
            enabled: false,
            max_calls: CODE_MAX_CALLS_DEFAULT,
            models: Vec::new(),
            timeout_secs: 0,
            timeout_max_secs: 0,
        }
    }
}

impl CodeMode {
    /// Clamps the call budget and drops blank or repeated model ids. Order is kept.
    pub fn normalized(mut self) -> Self {
        self.max_calls = self.max_calls.clamp(1, CODE_MAX_CALLS_HARD);
        let mut kept = Vec::new();
        for model in std::mem::take(&mut self.models) {
            let model = model.trim().to_string();
            if model.is_empty() || kept.iter().any(|have: &String| have == &model) || kept.len() >= 32 {
                continue;
            }
            kept.push(model);
        }
        self.models = kept;
        self
    }

    /// The active model may see `run_code`.
    pub fn offers(&self, model: &str) -> bool {
        self.enabled && self.models.iter().any(|id| id == model)
    }
}

impl Default for ModelFallbacks {
    fn default() -> Self {
        Self {
            models: Vec::new(),
            threshold: DEFAULT_FAILOVER_THRESHOLD,
            cooldown_secs: DEFAULT_FAILOVER_COOLDOWN_SECS,
        }
    }
}

impl ModelFallbacks {
    /// Clamp a client's numbers and drop blank ids. At most eight fallbacks.
    pub fn normalized(mut self) -> Self {
        self.threshold = self.threshold.clamp(1, 100);
        // One minute is the shortest pause that is still a cooldown; a week is the longest.
        self.cooldown_secs = self.cooldown_secs.clamp(60, 7 * 24 * 3600);
        self.models.retain(|m| !m.model.trim().is_empty());
        self.models.truncate(8);
        for slot in &mut self.models {
            slot.model = slot.model.trim().to_string();
        }
        self
    }
}

fn is_yes(value: &bool) -> bool {
    *value
}

#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Serialize, Deserialize, JsonSchema)]
#[serde(rename_all = "snake_case")]
pub enum PromptMode {
    /// Injected at the next turn boundary of the running task.
    #[default]
    Steer,
    /// Processed when the running task would otherwise finish.
    FollowUp,
}

#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize, JsonSchema)]
#[serde(tag = "type", rename_all = "snake_case")]
pub enum ApprovalDecision {
    Approve,
    /// Approves this call and what the request proposed for the rest of the session.
    ApproveForSession {
        /// Which of `proposed_grants` to keep, by index; the first when left out.
        #[serde(default, skip_serializing_if = "Option::is_none")]
        grant: Option<usize>,
        /// Keep that grant beyond the session too: written to the user's configuration under
        /// `[browser.sites]` (browser-design D-197). Not for "any site".
        #[serde(default, skip_serializing_if = "std::ops::Not::not")]
        persist: bool,
    },
    Deny {
        #[serde(default, skip_serializing_if = "Option::is_none")]
        feedback: Option<String>,
    },
    /// Deny and interrupt the whole task.
    Abort,
}

/// How much the session may do without asking. Deny and ask rules apply in every mode.
/// Deserializing also accepts the names used before protocol version 2.
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Serialize, JsonSchema)]
#[serde(rename_all = "kebab-case")]
pub enum PermissionMode {
    /// Every file change and every command that is not known to be read-only asks first.
    #[default]
    Manual,
    /// File changes and simple file-system commands inside the workspace run without asking.
    AcceptEdits,
    /// Routine workspace work runs automatically; ambiguous or external steps are reviewed by a
    /// safety classifier and risky actions ask first.
    Auto,
    /// Everything runs without asking, protected paths included. Only deny rules, ask rules
    /// and deleting a critical path still stop an action.
    BypassPermissions,
}

impl PermissionMode {
    pub const ALL: [PermissionMode; 4] = [
        PermissionMode::Manual,
        PermissionMode::AcceptEdits,
        PermissionMode::Auto,
        PermissionMode::BypassPermissions,
    ];

    pub fn as_str(self) -> &'static str {
        match self {
            PermissionMode::Manual => "manual",
            PermissionMode::AcceptEdits => "accept-edits",
            PermissionMode::Auto => "auto",
            PermissionMode::BypassPermissions => "bypass-permissions",
        }
    }

    /// The mode a name from before the rename stands for. `read-only` has no counterpart and
    /// becomes `manual`.
    pub fn from_legacy(name: &str) -> Option<PermissionMode> {
        match name {
            "ask" | "read-only" => Some(PermissionMode::Manual),
            "auto-edit" => Some(PermissionMode::AcceptEdits),
            "full-auto" => Some(PermissionMode::BypassPermissions),
            _ => None,
        }
    }

    /// Parses a mode name and says which current name a legacy one maps to, so that callers
    /// can tell the user.
    pub fn parse_with_notice(name: &str) -> Result<(PermissionMode, Option<String>), String> {
        if let Some(mode) = PermissionMode::ALL.into_iter().find(|m| m.as_str() == name) {
            return Ok((mode, None));
        }
        if let Some(mode) = PermissionMode::from_legacy(name) {
            return Ok((mode, Some(format!("permission mode '{name}' is now called '{mode}'"))));
        }
        if name == "plan" {
            return Err(format!("permission mode '{name}' is not available yet"));
        }
        Err(format!(
            "invalid permission mode '{name}' (expected manual, accept-edits, auto or bypass-permissions)"
        ))
    }
}

impl fmt::Display for PermissionMode {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())
    }
}

impl FromStr for PermissionMode {
    type Err = String;

    fn from_str(s: &str) -> Result<Self, Self::Err> {
        PermissionMode::parse_with_notice(s).map(|(mode, _)| mode)
    }
}

impl<'de> Deserialize<'de> for PermissionMode {
    fn deserialize<D: serde::Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        String::deserialize(deserializer)?.parse().map_err(serde::de::Error::custom)
    }
}

/// Command prefix rule for the bash tool.
#[derive(Clone, Debug, PartialEq, Eq, Serialize, Deserialize, JsonSchema)]
#[serde(deny_unknown_fields)]
pub struct CommandRule {
    pub prefix: Vec<String>,
    pub decision: RuleDecision,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub reason: Option<String>,
}

/// Permission for the browser tools on one origin, for the rest of the session
/// (docs/kernel/browser-design.md §7.3).
#[derive(Clone, Debug, PartialEq, Eq, Hash, Serialize, Deserialize, JsonSchema)]
pub struct SiteGrant {
    pub authority: GrantAuthority,
    /// `https://example.com`, or `*` for every site (navigation only).
    pub origin: String,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash, Serialize, Deserialize, JsonSchema)]
#[serde(rename_all = "snake_case")]
pub enum GrantAuthority {
    /// Open pages of the origin.
    Navigate,
    /// Open pages of the origin and act on them: click, type, select.
    Act,
    /// Run scripts in pages of the origin (`browser_eval`). Only this: it neither opens nor
    /// acts, and opening or acting never runs scripts. Kept for the session only, never in
    /// the configuration (browser-design §7.6, D-175 revised).
    Script,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize, Deserialize, JsonSchema)]
#[serde(rename_all = "snake_case")]
pub enum RuleDecision {
    Allow,
    Ask,
    Deny,
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn ops_round_trip_as_tagged_json() {
        let op = Op::prompt("hi");
        let json = serde_json::to_string(&op).unwrap();
        assert_eq!(json, r#"{"type":"prompt","input":[{"type":"text","text":"hi"}],"mode":"steer"}"#);
        let parsed: Op = serde_json::from_str(r#"{"type":"prompt","input":[{"type":"text","text":"x"}]}"#).unwrap();
        assert!(matches!(parsed, Op::Prompt { mode: PromptMode::Steer, commands: true, .. }));
        let plain: Op =
            serde_json::from_str(r#"{"type":"prompt","input":[{"type":"text","text":"/x"}],"commands":false}"#).unwrap();
        assert!(matches!(plain, Op::Prompt { commands: false, .. }));
        assert!(serde_json::to_string(&plain).unwrap().ends_with(r#""commands":false}"#));
        let named: Op = serde_json::from_str(r#"{"type":"prompt","input":[],"id":"hw_01"}"#).unwrap();
        assert!(matches!(&named, Op::Prompt { id: Some(id), .. } if id == "hw_01"));
        assert!(serde_json::to_string(&named).unwrap().ends_with(r#""id":"hw_01"}"#));
        assert!(valid_input_id("hw_01jcx-Z9") && !valid_input_id("") && !valid_input_id("a b") && !valid_input_id(&"x".repeat(65)));
        let approval: Op = serde_json::from_str(
            r#"{"type":"approval","call_id":"c1","decision":{"type":"deny","feedback":"no"}}"#,
        )
        .unwrap();
        assert_eq!(
            approval,
            Op::Approval {
                call_id: "c1".into(),
                decision: ApprovalDecision::Deny {
                    feedback: Some("no".into())
                }
            }
        );
        let mode = Op::SetPermissionMode { mode: PermissionMode::AcceptEdits };
        assert_eq!(
            serde_json::to_string(&mode).unwrap(),
            r#"{"type":"set_permission_mode","mode":"accept-edits"}"#
        );
        // Clients written against protocol version 1 keep working.
        let legacy: Op = serde_json::from_str(r#"{"type":"set_approval_mode","mode":"full-auto"}"#).unwrap();
        assert_eq!(legacy, Op::SetPermissionMode { mode: PermissionMode::BypassPermissions });
        assert_eq!(serde_json::to_string(&Op::Interrupt).unwrap(), r#"{"type":"interrupt"}"#);
    }

    /// Every op the schema (and therefore the generated clients) can send, parsed the way
    /// `session/op` parses it: `SessionOpParams`, whose `op` field is this enum. A new variant
    /// has to grow a sample here, or the names diverge from `schema.json`.
    #[test]
    fn every_schema_op_round_trips_through_session_op_params() {
        let schema: serde_json::Value = serde_json::from_str(include_str!("../schema.json")).unwrap();
        let one_of = schema["definitions"]["Op"]["oneOf"].as_array().expect("Op oneOf");
        let mut schema_names: Vec<&str> = one_of
            .iter()
            .map(|branch| branch["properties"]["type"]["enum"][0].as_str().expect("op type"))
            .collect();
        schema_names.sort_unstable();
        let samples = op_samples();
        let mut sample_names: Vec<&str> = samples.iter().map(|(name, _)| *name).collect();
        sample_names.sort_unstable();
        assert_eq!(sample_names, schema_names, "add a sample when Op gains a variant");
        for (name, json) in samples {
            let op: Op = serde_json::from_str(json).unwrap_or_else(|e| panic!("{name}: {e}"));
            let again = serde_json::to_string(&op).unwrap();
            let op2: Op = serde_json::from_str(&again).unwrap();
            assert_eq!(op, op2, "{name}");
            let wrapped = format!(r#"{{"session_id":"s","op":{json}}}"#);
            let params: crate::api::SessionOpParams =
                serde_json::from_str(&wrapped).unwrap_or_else(|e| panic!("session/op {name}: {e}"));
            assert_eq!(params.op, op, "{name}");
        }
        // Protocol v1 still sends this alias; it is the same variant as set_permission_mode.
        let legacy: crate::api::SessionOpParams = serde_json::from_str(
            r#"{"session_id":"s","op":{"type":"set_approval_mode","mode":"manual"}}"#,
        )
        .unwrap();
        assert!(matches!(legacy.op, Op::SetPermissionMode { mode: PermissionMode::Manual }));
        let err = serde_json::from_str::<crate::api::SessionOpParams>(
            r#"{"session_id":"s","op":{"type":"not_an_op"}}"#,
        )
        .unwrap_err()
        .to_string();
        assert!(err.contains("unknown variant"), "{err}");
        assert!(
            err.contains("`set_fallbacks`"),
            "this parser must accept set_fallbacks; an older her binary is what omits it: {err}"
        );
    }

    fn op_samples() -> Vec<(&'static str, &'static str)> {
        vec![
            ("prompt", r#"{"type":"prompt","input":[]}"#),
            ("resend", r#"{"type":"resend","message_id":"m","input":[]}"#),
            ("continue", r#"{"type":"continue"}"#),
            ("interrupt", r#"{"type":"interrupt"}"#),
            ("withdraw", r#"{"type":"withdraw","id":"i"}"#),
            ("requeue", r#"{"type":"requeue","id":"i","mode":"steer"}"#),
            ("steer_now", r#"{"type":"steer_now"}"#),
            ("agent_interrupt", r#"{"type":"agent_interrupt","agent":"a"}"#),
            ("approval", r#"{"type":"approval","call_id":"c","decision":{"type":"approve"}}"#),
            (
                "agent_approval",
                r#"{"type":"agent_approval","agent":"a","call_id":"c","decision":{"type":"approve"}}"#,
            ),
            ("set_model", r#"{"type":"set_model","model":"p/m"}"#),
            (
                "set_fallbacks",
                r#"{"type":"set_fallbacks","models":[{"model":"other/m","thinking":"low"}],"threshold":3,"cooldown_secs":3600}"#,
            ),
            (
                "set_code_mode",
                r#"{"type":"set_code_mode","enabled":true,"max_calls":10,"models":["p/m"]}"#,
            ),
            ("set_permission_mode", r#"{"type":"set_permission_mode","mode":"manual"}"#),
            ("set_title", r#"{"type":"set_title","title":"t"}"#),
            ("set_archived", r#"{"type":"set_archived","archived":true}"#),
            ("compact", r#"{"type":"compact"}"#),
            ("shutdown", r#"{"type":"shutdown"}"#),
        ]
    }

    #[test]
    fn approve_for_session_takes_an_optional_grant() {
        // Clients that predate site grants send no index.
        let plain: ApprovalDecision = serde_json::from_str(r#"{"type":"approve_for_session"}"#).unwrap();
        assert_eq!(plain, ApprovalDecision::ApproveForSession { grant: None, persist: false });
        assert_eq!(serde_json::to_string(&plain).unwrap(), r#"{"type":"approve_for_session"}"#);
        let second: ApprovalDecision = serde_json::from_str(r#"{"type":"approve_for_session","grant":1}"#).unwrap();
        assert_eq!(second, ApprovalDecision::ApproveForSession { grant: Some(1), persist: false });
        let kept: ApprovalDecision = serde_json::from_str(r#"{"type":"approve_for_session","grant":0,"persist":true}"#).unwrap();
        assert_eq!(kept, ApprovalDecision::ApproveForSession { grant: Some(0), persist: true });
        let grant = SiteGrant {
            authority: GrantAuthority::Act,
            origin: "https://example.com".into(),
        };
        assert_eq!(
            serde_json::to_string(&grant).unwrap(),
            r#"{"authority":"act","origin":"https://example.com"}"#
        );
    }

    #[test]
    fn permission_mode_names() {
        for mode in PermissionMode::ALL {
            assert_eq!(mode.as_str().parse::<PermissionMode>(), Ok(mode));
            assert_eq!(serde_json::to_string(&mode).unwrap(), format!("\"{mode}\""));
        }
        for (legacy, mode) in [
            ("ask", PermissionMode::Manual),
            ("read-only", PermissionMode::Manual),
            ("auto-edit", PermissionMode::AcceptEdits),
            ("full-auto", PermissionMode::BypassPermissions),
        ] {
            let (parsed, notice) = PermissionMode::parse_with_notice(legacy).unwrap();
            assert_eq!(parsed, mode);
            assert!(notice.unwrap().contains(mode.as_str()));
            assert_eq!(serde_json::from_str::<PermissionMode>(&format!("\"{legacy}\"")).unwrap(), mode);
        }
        assert_eq!("auto".parse::<PermissionMode>(), Ok(PermissionMode::Auto));
        assert!("plan".parse::<PermissionMode>().unwrap_err().contains("not available yet"));
        assert!("yolo".parse::<PermissionMode>().unwrap_err().contains("expected manual"));
    }
}
