//! 触发任务：与定时任务并列的独立模块。按间隔跑检查脚本，条件成立才叫醒 Her。
//! 定时任务的表、调度和协议一律不动。

use her_core::HerHome;
use her_core::JsonlStore;
use her_core::routine::RoutineRun;
use her_core::routine::RunOutcome;
use her_llm::UsageTotals;
use her_protocol::bot::BotTriggerCreateParams;
use her_protocol::bot::BotTriggerResult;
use her_protocol::bot::BotTriggerRunResult;
use her_protocol::bot::BotTriggerRunsResult;
use her_protocol::bot::BotTriggerUpdateParams;
use her_protocol::bot::BotTriggersResult;
use her_protocol::bot::RoutineOutcome;
use her_protocol::bot::RoutineRunBrief;
use her_protocol::bot::RoutineRunInfo;
use her_protocol::bot::TriggerDetail;
use her_protocol::bot::TriggerMode as ProtoMode;
use her_protocol::bot::TriggerState;
use her_protocol::bot::TriggerSummary;
use her_rpc::RpcError;
use jiff::SignedDuration;
use jiff::Timestamp;
use parking_lot::Mutex;
use rusqlite::Connection;
use rusqlite::OptionalExtension as _;
use rusqlite::Row;
use rusqlite::params;
use std::sync::Arc;
use std::sync::OnceLock;
use std::sync::Weak;
use std::sync::atomic::AtomicBool;
use std::sync::atomic::Ordering;
use std::time::Duration;
use tokio::sync::Notify;
use tokio_util::sync::CancellationToken;

use crate::bots::Registry;
use crate::db::Db;
use crate::errors;
use crate::routines::stamp;
use crate::server::Inner;
use crate::server::Server;
use crate::trigger_check::CheckVerdict;
use crate::trigger_check::DEFAULT_INTERVAL_SECS;
use crate::trigger_check::TriggerMode;
use crate::trigger_check::parse_interval;
use crate::trigger_check::parse_retries;
use crate::trigger_check::prompt_with_output;
use crate::trigger_check::run_with_retries;
use crate::trigger_check::should_fire;
use crate::trigger_check::when_text;

/// 触发任务自己的表。只追加，不改定时任务的旧表。
pub(crate) const SCHEMA_V5: &str = "
CREATE TABLE triggers (
  id            TEXT PRIMARY KEY,
  bot_id        TEXT NOT NULL,
  name          TEXT NOT NULL,
  prompt        TEXT NOT NULL,
  script        TEXT NOT NULL,
  interval_secs INTEGER NOT NULL,
  mode          TEXT NOT NULL,
  retries       INTEGER NOT NULL,
  enabled       INTEGER NOT NULL,
  created_at    TEXT NOT NULL,
  updated_at    TEXT NOT NULL,
  last_check    TEXT,
  last_matched  INTEGER,
  last_output   TEXT,
  failures      INTEGER NOT NULL DEFAULT 0,
  deleted_at    TEXT
) STRICT;
CREATE INDEX triggers_by_bot ON triggers(bot_id) WHERE deleted_at IS NULL;
CREATE TABLE trigger_runs (
  id         TEXT PRIMARY KEY,
  trigger_id TEXT NOT NULL REFERENCES triggers(id),
  bot_id     TEXT NOT NULL,
  scheduled  TEXT NOT NULL,
  started    TEXT,
  ended      TEXT,
  outcome    TEXT,
  note       TEXT,
  report     TEXT,
  delivered  TEXT,
  log        TEXT,
  usage      TEXT
) STRICT;
CREATE INDEX trigger_runs_by_trigger ON trigger_runs(trigger_id, id DESC);
";

const CHECK_EVERY: Duration = Duration::from_secs(1);
const RUNS_PAGE: u32 = 20;
const LATE_AFTER: SignedDuration = SignedDuration::from_mins(2);

#[derive(Clone, Debug)]
struct Trigger {
    id: String,
    bot: String,
    name: String,
    prompt: String,
    script: String,
    interval_secs: u64,
    mode: TriggerMode,
    retries: u32,
    enabled: bool,
    created_at: String,
    last_check: Option<Timestamp>,
    last_matched: Option<bool>,
    last_output: Option<String>,
    failures: u32,
    running: Option<CancellationToken>,
    last_run: Option<(String, RoutineRunBrief)>,
    /// 检查脚本正在跑。只在内存里，防止 run_now 与 poll_at 重叠。
    checking: bool,
}

impl Trigger {
    fn state(&self) -> TriggerState {
        if self.enabled {
            TriggerState::Active
        } else {
            TriggerState::Paused
        }
    }

    fn due(&self, now: Timestamp) -> bool {
        if !self.enabled {
            return false;
        }
        match self.last_check {
            None => true,
            Some(at) => {
                now.duration_since(at) >= SignedDuration::from_secs(self.interval_secs as i64)
            }
        }
    }

    fn next_check(&self, now: Timestamp) -> Option<Timestamp> {
        if !self.enabled {
            return None;
        }
        Some(match self.last_check {
            None => now,
            Some(at) => at
                .checked_add(SignedDuration::from_secs(self.interval_secs as i64))
                .unwrap_or(now),
        })
    }

    fn summary(&self, now: Timestamp) -> TriggerSummary {
        TriggerSummary {
            id: self.id.clone(),
            name: self.name.clone(),
            when: when_text(self.interval_secs, self.mode),
            state: self.state(),
            running: self.running.is_some(),
            next_check: self.next_check(now).map(stamp),
            last_run: self.last_run.as_ref().map(|(_, brief)| brief.clone()),
        }
    }

    fn detail(&self, now: Timestamp) -> TriggerDetail {
        TriggerDetail {
            summary: self.summary(now),
            prompt: self.prompt.clone(),
            script: self.script.clone(),
            interval_secs: self.interval_secs,
            mode: match self.mode {
                TriggerMode::Edge => ProtoMode::Edge,
                TriggerMode::Direct => ProtoMode::Direct,
            },
            retries: self.retries,
            created_at: self.created_at.clone(),
        }
    }
}

/// 一次该叫醒 Her 的检查。
#[derive(Clone, Debug)]
pub(crate) struct TriggerFire {
    pub run: RoutineRun,
    pub bot: String,
    pub stop: CancellationToken,
}

struct State {
    triggers: Vec<Trigger>,
    loaded: bool,
}

pub(crate) struct Triggers {
    home: HerHome,
    bots: Arc<Registry>,
    routines: Arc<crate::routines::Routines>,
    server: OnceLock<Weak<Inner>>,
    state: Mutex<State>,
    changing: Arc<tokio::sync::Mutex<()>>,
    wake: Notify,
    stop: OnceLock<CancellationToken>,
    closing: AtomicBool,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) enum TriggerError {
    NotFound(String),
    Busy,
    Unavailable(String),
    Invalid(String),
}

impl TriggerError {
    fn for_client(self) -> RpcError {
        match self {
            TriggerError::NotFound(id) => errors::trigger_not_found(&id),
            TriggerError::Busy => errors::trigger_busy(),
            TriggerError::Unavailable(why) => errors::triggers_unavailable(why),
            TriggerError::Invalid(why) => RpcError::invalid_params(why),
        }
    }
}

impl From<crate::db::DbError> for TriggerError {
    fn from(error: crate::db::DbError) -> Self {
        TriggerError::Unavailable(error.to_string())
    }
}

fn new_trigger_id() -> String {
    const DIGITS: &[u8] = b"abcdefghijklmnopqrstuvwxyz0123456789";
    let mut bits = uuid::Uuid::now_v7().as_u128();
    let mut id = String::from("t_");
    for _ in 0..6 {
        id.push(DIGITS[(bits % DIGITS.len() as u128) as usize] as char);
        bits /= DIGITS.len() as u128;
    }
    id
}

fn is_duplicate(error: &rusqlite::Error) -> bool {
    matches!(error, rusqlite::Error::SqliteFailure(e, _) if e.code == rusqlite::ErrorCode::ConstraintViolation)
}

fn mode_of(text: &str) -> TriggerMode {
    TriggerMode::parse(text).unwrap_or(TriggerMode::Edge)
}

fn proto_mode(mode: ProtoMode) -> TriggerMode {
    match mode {
        ProtoMode::Edge => TriggerMode::Edge,
        ProtoMode::Direct => TriggerMode::Direct,
    }
}

fn outcome_text(outcome: RoutineOutcome) -> &'static str {
    match outcome {
        RoutineOutcome::Reported => "reported",
        RoutineOutcome::Quiet => "quiet",
        RoutineOutcome::Failed => "failed",
        RoutineOutcome::Interrupted => "interrupted",
        RoutineOutcome::Skipped => "skipped",
    }
}

fn outcome_of(text: &str) -> Option<RoutineOutcome> {
    Some(match text {
        "reported" => RoutineOutcome::Reported,
        "quiet" => RoutineOutcome::Quiet,
        "failed" => RoutineOutcome::Failed,
        "interrupted" => RoutineOutcome::Interrupted,
        "skipped" => RoutineOutcome::Skipped,
        _ => return None,
    })
}

fn trigger_from(row: &Row<'_>) -> rusqlite::Result<Trigger> {
    let last_check: Option<String> = row.get("last_check")?;
    let last_matched: Option<i64> = row.get("last_matched")?;
    Ok(Trigger {
        id: row.get("id")?,
        bot: row.get("bot_id")?,
        name: row.get("name")?,
        prompt: row.get("prompt")?,
        script: row.get("script")?,
        interval_secs: row.get::<_, i64>("interval_secs")? as u64,
        mode: mode_of(&row.get::<_, String>("mode")?),
        retries: row.get::<_, i64>("retries")? as u32,
        enabled: row.get("enabled")?,
        created_at: row.get("created_at")?,
        last_check: last_check.and_then(|t| t.parse().ok()),
        last_matched: last_matched.map(|v| v != 0),
        last_output: row.get("last_output")?,
        failures: row.get::<_, i64>("failures")? as u32,
        running: None,
        last_run: None,
        checking: false,
    })
}

fn read_triggers(conn: &Connection) -> rusqlite::Result<Vec<Trigger>> {
    let mut statement =
        conn.prepare("SELECT * FROM triggers WHERE deleted_at IS NULL ORDER BY created_at, id")?;
    let mut triggers = statement
        .query_map([], trigger_from)?
        .collect::<rusqlite::Result<Vec<_>>>()?;
    let mut last = conn.prepare(
        "SELECT id, started, outcome, delivered FROM trigger_runs WHERE trigger_id = ?1 AND started IS NOT NULL ORDER BY id DESC LIMIT 1",
    )?;
    for trigger in &mut triggers {
        trigger.last_run = last
            .query_row([&trigger.id], |row| {
                let outcome: Option<String> = row.get("outcome")?;
                Ok((
                    row.get("id")?,
                    RoutineRunBrief {
                        started: row.get("started")?,
                        outcome: outcome.as_deref().and_then(outcome_of),
                        delivered: row.get("delivered")?,
                    },
                ))
            })
            .optional()?;
    }
    Ok(triggers)
}

fn insert_trigger(conn: &Connection, trigger: &Trigger, at: &str) -> rusqlite::Result<String> {
    loop {
        let id = new_trigger_id();
        let inserted = conn.execute(
            "INSERT INTO triggers (id, bot_id, name, prompt, script, interval_secs, mode, retries, enabled, created_at, updated_at)
             VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, 1, ?9, ?9)",
            params![
                id,
                trigger.bot,
                trigger.name,
                trigger.prompt,
                trigger.script,
                trigger.interval_secs as i64,
                trigger.mode.as_str(),
                trigger.retries as i64,
                at
            ],
        );
        match inserted {
            Ok(_) => return Ok(id),
            Err(err) if is_duplicate(&err) => {}
            Err(err) => return Err(err),
        }
    }
}

fn save_definition(conn: &Connection, trigger: &Trigger, at: &str) -> rusqlite::Result<()> {
    conn.execute(
        "UPDATE triggers SET name = ?2, prompt = ?3, script = ?4, interval_secs = ?5, mode = ?6, retries = ?7,
         enabled = ?8, updated_at = ?9 WHERE id = ?1",
        params![
            trigger.id,
            trigger.name,
            trigger.prompt,
            trigger.script,
            trigger.interval_secs as i64,
            trigger.mode.as_str(),
            trigger.retries as i64,
            trigger.enabled,
            at
        ],
    )?;
    Ok(())
}

fn save_check(conn: &Connection, trigger: &Trigger) -> rusqlite::Result<()> {
    conn.execute(
        "UPDATE triggers SET last_check = ?2, last_matched = ?3, last_output = ?4, failures = ?5 WHERE id = ?1",
        params![
            trigger.id,
            trigger.last_check.map(stamp),
            trigger.last_matched.map(|m| if m { 1 } else { 0 }),
            trigger.last_output,
            trigger.failures as i64
        ],
    )?;
    Ok(())
}

fn save_start(
    conn: &Connection,
    trigger: &str,
    bot: &str,
    run: &str,
    slot: &str,
    started: &str,
) -> rusqlite::Result<()> {
    conn.execute(
        "INSERT INTO trigger_runs (id, trigger_id, bot_id, scheduled, started) VALUES (?1, ?2, ?3, ?4, ?5)",
        params![run, trigger, bot, slot, started],
    )?;
    Ok(())
}

fn save_closed_run(
    conn: &Connection,
    trigger: &str,
    bot: &str,
    run: &str,
    at: &str,
    outcome: &str,
    note: &str,
) -> rusqlite::Result<()> {
    conn.execute(
        "INSERT INTO trigger_runs (id, trigger_id, bot_id, scheduled, started, ended, outcome, note) VALUES (?1, ?2, ?3, ?4, ?4, ?4, ?5, ?6)",
        params![run, trigger, bot, at, outcome, note],
    )?;
    Ok(())
}

/// 一次 Her 运行结束时写回 trigger_runs 的字段。
struct TriggerRunEnd {
    run: String,
    at: String,
    outcome: RoutineOutcome,
    note: Option<String>,
    report: Option<String>,
    log: Option<String>,
    usage: Option<String>,
}

fn save_end(conn: &Connection, end: &TriggerRunEnd) -> rusqlite::Result<()> {
    conn.execute(
        "UPDATE trigger_runs SET ended = ?2, outcome = ?3, note = ?4, report = ?5, log = ?6, usage = ?7 WHERE id = ?1",
        params![end.run, end.at, outcome_text(end.outcome), end.note, end.report, end.log, end.usage],
    )?;
    Ok(())
}

const RUN_COLUMNS: &str =
    "id, scheduled, started, ended, outcome, note, report, delivered, log, usage";

fn run_from(row: &Row<'_>) -> rusqlite::Result<RoutineRunInfo> {
    let scheduled: String = row.get("scheduled")?;
    let started: Option<String> = row.get("started")?;
    let outcome: Option<String> = row.get("outcome")?;
    let log: Option<String> = row.get("log")?;
    let usage: Option<String> = row.get("usage")?;
    let late = match (
        scheduled.parse::<Timestamp>(),
        started.as_deref().map(str::parse::<Timestamp>),
    ) {
        (Ok(due), Some(Ok(began))) => began.duration_since(due) > LATE_AFTER,
        _ => false,
    };
    Ok(RoutineRunInfo {
        id: row.get("id")?,
        scheduled,
        started,
        ended: row.get("ended")?,
        outcome: outcome.as_deref().and_then(outcome_of),
        note: row.get("note")?,
        report: row.get("report")?,
        delivered: row.get("delivered")?,
        late,
        has_log: log.is_some(),
        usage: usage
            .as_deref()
            .and_then(|text| serde_json::from_str::<UsageTotals>(text).ok()),
    })
}

fn read_runs(
    conn: &Connection,
    trigger: &str,
    before: Option<&str>,
    limit: u32,
) -> rusqlite::Result<Vec<RoutineRunInfo>> {
    let sql = format!(
        "SELECT {RUN_COLUMNS} FROM trigger_runs WHERE trigger_id = ?1 AND (?2 IS NULL OR id < ?2) ORDER BY id DESC LIMIT ?3"
    );
    let mut statement = conn.prepare_cached(&sql)?;
    statement
        .query_map(params![trigger, before, limit], run_from)?
        .collect()
}

fn recover(conn: &mut Connection, now: Timestamp) -> rusqlite::Result<Vec<Trigger>> {
    let at = stamp(now);
    let tx = conn.transaction()?;
    tx.execute(
        "UPDATE trigger_runs SET outcome = 'interrupted', ended = ?1 WHERE outcome IS NULL",
        [&at],
    )?;
    let triggers = read_triggers(&tx)?;
    tx.commit()?;
    Ok(triggers)
}

impl Triggers {
    pub(crate) fn new(
        home: HerHome,
        bots: Arc<Registry>,
        routines: Arc<crate::routines::Routines>,
    ) -> Arc<Self> {
        Arc::new(Self {
            home,
            bots,
            routines,
            server: OnceLock::new(),
            state: Mutex::new(State {
                triggers: Vec::new(),
                loaded: false,
            }),
            changing: Arc::default(),
            wake: Notify::new(),
            stop: OnceLock::new(),
            closing: AtomicBool::new(false),
        })
    }

    pub(crate) fn bind(&self, server: Weak<Inner>) {
        let _ = self.server.set(server);
    }

    fn server(&self) -> Option<Server> {
        self.server.get().and_then(Weak::upgrade).map(Server)
    }

    pub(crate) fn start(self: &Arc<Self>, stop: CancellationToken) {
        let _ = self.stop.set(stop);
        let Ok(changing) = self.changing.clone().try_lock_owned() else {
            return;
        };
        let triggers = self.clone();
        tokio::spawn(async move {
            triggers.load().await;
            drop(changing);
            triggers.schedule().await;
        });
    }

    async fn load(&self) {
        // 等定时任务那边把共用的 her.db 打开（或确认还没有库）。
        for _ in 0..100 {
            if !self.routines.records_ready() {
                tokio::time::sleep(Duration::from_millis(20)).await;
                continue;
            }
            match self.routines.database() {
                Ok(Some(db)) => {
                    let now = Timestamp::now();
                    match db.call(move |conn| recover(conn, now)).await {
                        Ok(triggers) => {
                            let mut state = self.state.lock();
                            state.triggers = triggers;
                            state.loaded = true;
                        }
                        Err(err) => tracing::warn!("triggers are not available: {err}"),
                    }
                    return;
                }
                Ok(None) | Err(_) => {
                    self.state.lock().loaded = true;
                    return;
                }
            }
        }
        self.state.lock().loaded = true;
    }

    async fn db(&self) -> Result<Db, TriggerError> {
        match self.routines.database() {
            Ok(Some(db)) => Ok(db),
            Ok(None) => self
                .routines
                .database_for_new()
                .await
                .ok_or_else(|| TriggerError::Unavailable("there is no database yet".into())),
            Err(why) => Err(TriggerError::Unavailable(why)),
        }
    }

    async fn schedule(self: Arc<Self>) {
        let Some(stop) = self.stop.get().cloned() else {
            return;
        };
        loop {
            let now = Timestamp::now();
            let fires = self.poll_at(now).await;
            for fire in fires {
                self.launch(fire);
            }
            tokio::select! {
                _ = stop.cancelled() => return,
                _ = self.wake.notified() => {}
                _ = tokio::time::sleep(CHECK_EVERY) => {}
            }
            if self.closing.load(Ordering::Relaxed) {
                return;
            }
        }
    }

    /// 看到点的触发任务就跑检查脚本。测试直接调这个。
    pub(crate) async fn poll_at(&self, now: Timestamp) -> Vec<TriggerFire> {
        if !self.state.lock().loaded {
            self.load().await;
        }
        let due: Vec<String> = {
            let state = self.state.lock();
            state
                .triggers
                .iter()
                .filter(|t| t.due(now) && !t.checking && self.bots.exists(&t.bot))
                .map(|t| t.id.clone())
                .collect()
        };
        let mut fires = Vec::new();
        for id in due {
            match self.check_one(&id, now, false).await {
                Ok(Some(fire)) => fires.push(fire),
                Ok(None) => {}
                Err(err) => tracing::warn!(trigger = %id, "cannot run a trigger check: {err:?}"),
            }
        }
        fires
    }

    async fn check_one(
        &self,
        id: &str,
        now: Timestamp,
        force: bool,
    ) -> Result<Option<TriggerFire>, TriggerError> {
        let trigger = {
            let mut state = self.state.lock();
            let Some(kept) = state.triggers.iter_mut().find(|t| t.id == id) else {
                return Ok(None);
            };
            if kept.checking {
                return if force {
                    Err(TriggerError::Busy)
                } else {
                    Ok(None)
                };
            }
            if !force && !kept.due(now) {
                return Ok(None);
            }
            if !force && !kept.enabled {
                return Ok(None);
            }
            kept.checking = true;
            kept.clone()
        };
        let _guard = CheckGuard {
            triggers: self,
            id: trigger.id.clone(),
        };
        let cwd = self.home.bot_files_dir(&trigger.bot);
        let (verdict, _) = run_with_retries(&trigger.script, &cwd, trigger.retries).await;
        self.apply_verdict(&trigger.id, verdict, now, force).await
    }

    async fn apply_verdict(
        &self,
        id: &str,
        verdict: CheckVerdict,
        now: Timestamp,
        force: bool,
    ) -> Result<Option<TriggerFire>, TriggerError> {
        let _changing = self.changing.lock().await;
        // 只改检查结果字段，保留检查期间用户刚改过的脚本、间隔等定义。
        let Some(mut trigger) = self
            .state
            .lock()
            .triggers
            .iter()
            .find(|t| t.id == id)
            .cloned()
        else {
            return Ok(None);
        };
        let db = self.db().await?;
        trigger.last_check = Some(now);
        match verdict {
            CheckVerdict::Error { message } => {
                trigger.failures = trigger.failures.saturating_add(1);
                trigger.last_output = Some(message.clone());
                let run = format!("run_{}", uuid::Uuid::now_v7());
                let (tid, bot, at, note) =
                    (trigger.id.clone(), trigger.bot.clone(), stamp(now), message);
                db.call(move |conn| {
                    save_closed_run(conn, &tid, &bot, &run, &at, "failed", &note)?;
                    Ok(())
                })
                .await?;
                let row = trigger.clone();
                db.call(move |conn| save_check(conn, &row)).await?;
                self.replace(trigger);
                Ok(None)
            }
            CheckVerdict::Unmatched { output } => {
                trigger.last_matched = Some(false);
                trigger.last_output = Some(output);
                trigger.failures = 0;
                let row = trigger.clone();
                db.call(move |conn| save_check(conn, &row)).await?;
                self.replace(trigger);
                Ok(None)
            }
            CheckVerdict::Matched { output } => {
                let fire = should_fire(trigger.mode, trigger.last_matched, true) || force;
                trigger.last_matched = Some(true);
                trigger.last_output = Some(output.clone());
                trigger.failures = 0;
                if !fire {
                    let row = trigger.clone();
                    db.call(move |conn| save_check(conn, &row)).await?;
                    self.replace(trigger);
                    return Ok(None);
                }
                if trigger.running.is_some() {
                    let run = format!("run_{}", uuid::Uuid::now_v7());
                    let (tid, bot, at) = (trigger.id.clone(), trigger.bot.clone(), stamp(now));
                    db.call(move |conn| {
                        save_closed_run(
                            conn,
                            &tid,
                            &bot,
                            &run,
                            &at,
                            "skipped",
                            "the run before it had not finished",
                        )
                    })
                    .await?;
                    let row = trigger.clone();
                    db.call(move |conn| save_check(conn, &row)).await?;
                    self.replace(trigger);
                    return Ok(None);
                }
                let started = self.begin(db, trigger, output, now).await?;
                Ok(Some(started))
            }
        }
    }

    async fn begin(
        &self,
        db: Db,
        mut trigger: Trigger,
        output: String,
        now: Timestamp,
    ) -> Result<TriggerFire, TriggerError> {
        let run_id = format!("run_{}", uuid::Uuid::now_v7());
        let started = stamp(now);
        {
            let (tid, bot, run, started) = (
                trigger.id.clone(),
                trigger.bot.clone(),
                run_id.clone(),
                started.clone(),
            );
            db.call(move |conn| save_start(conn, &tid, &bot, &run, &started, &started))
                .await?;
        }
        let row = trigger.clone();
        db.call(move |conn| save_check(conn, &row)).await?;
        let stop = CancellationToken::new();
        trigger.running = Some(stop.clone());
        trigger.last_run = Some((
            run_id.clone(),
            RoutineRunBrief {
                started: started.clone(),
                outcome: None,
                delivered: None,
            },
        ));
        let prompt = prompt_with_output(&trigger.prompt, &output);
        let fire = TriggerFire {
            run: RoutineRun {
                id: run_id,
                routine_id: trigger.id.clone(),
                name: trigger.name.clone(),
                prompt,
                scheduled: started,
                now: stamp(now),
                late: false,
                report_failure: trigger.failures == 0,
            },
            bot: trigger.bot.clone(),
            stop,
        };
        self.replace(trigger);
        Ok(fire)
    }

    fn launch(self: &Arc<Self>, fire: TriggerFire) {
        let Some(server) = self.server() else {
            // 测试里没有服务：立刻记成 quiet，方便断言开了几次火。
            let triggers = self.clone();
            tokio::spawn(async move {
                let ended = RunOutcome {
                    outcome: RoutineOutcome::Quiet,
                    note: Some(fire.run.prompt.clone()),
                    report: None,
                    log: None,
                    usage: UsageTotals::default(),
                };
                triggers.finish(&fire, ended, Timestamp::now()).await;
            });
            return;
        };
        let triggers = self.clone();
        tokio::spawn(async move {
            let ended = server.carry_out_trigger_run(&fire).await;
            triggers.finish(&fire, ended, Timestamp::now()).await;
        });
    }

    async fn finish(&self, fire: &TriggerFire, ended: RunOutcome, now: Timestamp) {
        let _changing = self.changing.lock().await;
        let end = TriggerRunEnd {
            run: fire.run.id.clone(),
            at: stamp(now),
            outcome: ended.outcome,
            note: ended.note.clone(),
            report: ended.report.clone(),
            log: ended.log.as_ref().map(|p| p.to_string_lossy().into_owned()),
            usage: serde_json::to_string(&ended.usage).ok(),
        };
        if let Ok(db) = self.db().await {
            let _ = db.call(move |conn| save_end(conn, &end)).await;
        }
        if let Some(trigger) = self
            .state
            .lock()
            .triggers
            .iter_mut()
            .find(|t| t.id == fire.run.routine_id)
        {
            trigger.running = None;
            if let Some((run, brief)) = &mut trigger.last_run
                && *run == fire.run.id
            {
                brief.outcome = Some(ended.outcome);
            }
        }
        self.wake.notify_one();
    }

    fn replace(&self, trigger: Trigger) {
        let mut state = self.state.lock();
        if let Some(kept) = state.triggers.iter_mut().find(|t| t.id == trigger.id) {
            *kept = trigger;
        }
    }

    pub(crate) fn any_active(&self) -> bool {
        self.state.lock().triggers.iter().any(|t| t.enabled)
    }

    pub(crate) async fn close(&self) {
        self.closing.store(true, Ordering::Relaxed);
        self.wake.notify_one();
    }

    pub(crate) async fn bot_deleted(&self, bot: &str) {
        let _changing = self.changing.lock().await;
        let Ok(db) = self.db().await else {
            return;
        };
        let (id, at) = (bot.to_string(), stamp(Timestamp::now()));
        let _ = db
            .call(move |conn| {
                conn.execute(
                    "UPDATE triggers SET deleted_at = ?2 WHERE bot_id = ?1 AND deleted_at IS NULL",
                    params![id, at],
                )
            })
            .await;
        let mut state = self.state.lock();
        for trigger in state.triggers.iter().filter(|t| t.bot == bot) {
            if let Some(stop) = &trigger.running {
                stop.cancel();
            }
        }
        state.triggers.retain(|t| t.bot != bot);
    }

    fn find(&self, bot: &str, id: &str) -> Result<Trigger, TriggerError> {
        self.state
            .lock()
            .triggers
            .iter()
            .find(|t| t.id == id && t.bot == bot)
            .cloned()
            .ok_or_else(|| TriggerError::NotFound(id.to_string()))
    }

    fn validate_new(
        name: &str,
        prompt: &str,
        script: &str,
        interval_secs: u64,
        retries: u32,
    ) -> Result<(), TriggerError> {
        if name.trim().is_empty() {
            return Err(TriggerError::Invalid("name is required".into()));
        }
        if prompt.trim().is_empty() {
            return Err(TriggerError::Invalid("prompt is required".into()));
        }
        if script.trim().is_empty() {
            return Err(TriggerError::Invalid("script is required".into()));
        }
        parse_interval(&interval_secs.to_string()).map_err(TriggerError::Invalid)?;
        parse_retries(retries).map_err(TriggerError::Invalid)?;
        Ok(())
    }

    pub(crate) async fn list(&self, bot: &str) -> Result<BotTriggersResult, TriggerError> {
        if !self.state.lock().loaded {
            self.load().await;
        }
        let now = Timestamp::now();
        let triggers = self
            .state
            .lock()
            .triggers
            .iter()
            .filter(|t| t.bot == bot)
            .map(|t| t.summary(now))
            .collect();
        Ok(BotTriggersResult {
            triggers,
            error: None,
        })
    }

    pub(crate) async fn create(
        &self,
        p: BotTriggerCreateParams,
    ) -> Result<TriggerDetail, TriggerError> {
        // 客户端没填间隔时用默认 60 秒。
        let interval_secs = if p.interval_secs == 0 {
            DEFAULT_INTERVAL_SECS
        } else {
            p.interval_secs
        };
        Self::validate_new(&p.name, &p.prompt, &p.script, interval_secs, p.retries)?;
        if !self.state.lock().loaded {
            self.load().await;
        }
        let _changing = self.changing.lock().await;
        let db = self.db().await?;
        let now = Timestamp::now();
        let mut trigger = Trigger {
            id: String::new(),
            bot: p.bot_id,
            name: p.name.trim().to_string(),
            prompt: p.prompt.trim().to_string(),
            script: p.script,
            interval_secs,
            mode: proto_mode(p.mode),
            retries: p.retries,
            enabled: true,
            created_at: stamp(now),
            last_check: Some(now),
            last_matched: None,
            last_output: None,
            failures: 0,
            running: None,
            last_run: None,
            checking: false,
        };
        let row = trigger.clone();
        let at = stamp(now);
        trigger.id = db.call(move |conn| insert_trigger(conn, &row, &at)).await?;
        let detail = trigger.detail(now);
        self.state.lock().triggers.push(trigger);
        self.state.lock().loaded = true;
        self.wake.notify_one();
        Ok(detail)
    }

    pub(crate) async fn update(
        &self,
        p: BotTriggerUpdateParams,
    ) -> Result<TriggerDetail, TriggerError> {
        let _changing = self.changing.lock().await;
        let mut trigger = self.find(&p.bot_id, &p.trigger_id)?;
        if let Some(name) = p.name {
            if name.trim().is_empty() {
                return Err(TriggerError::Invalid("name is required".into()));
            }
            trigger.name = name.trim().to_string();
        }
        if let Some(prompt) = p.prompt {
            if prompt.trim().is_empty() {
                return Err(TriggerError::Invalid("prompt is required".into()));
            }
            trigger.prompt = prompt;
        }
        if let Some(script) = p.script {
            if script.trim().is_empty() {
                return Err(TriggerError::Invalid("script is required".into()));
            }
            trigger.script = script;
        }
        if let Some(interval) = p.interval_secs {
            parse_interval(&interval.to_string()).map_err(TriggerError::Invalid)?;
            trigger.interval_secs = interval;
        }
        if let Some(mode) = p.mode {
            trigger.mode = proto_mode(mode);
        }
        if let Some(retries) = p.retries {
            parse_retries(retries).map_err(TriggerError::Invalid)?;
            trigger.retries = retries;
        }
        let now = Timestamp::now();
        let db = self.db().await?;
        let row = trigger.clone();
        let at = stamp(now);
        db.call(move |conn| save_definition(conn, &row, &at))
            .await?;
        let detail = trigger.detail(now);
        self.replace(trigger);
        self.wake.notify_one();
        Ok(detail)
    }

    pub(crate) async fn set_enabled(
        &self,
        bot: &str,
        id: &str,
        enabled: bool,
    ) -> Result<(), TriggerError> {
        let _changing = self.changing.lock().await;
        let mut trigger = self.find(bot, id)?;
        trigger.enabled = enabled;
        if enabled {
            trigger.last_check = Some(Timestamp::now());
        }
        let db = self.db().await?;
        let row = trigger.clone();
        let at = stamp(Timestamp::now());
        db.call(move |conn| save_definition(conn, &row, &at))
            .await?;
        self.replace(trigger);
        self.wake.notify_one();
        Ok(())
    }

    pub(crate) async fn delete(&self, bot: &str, id: &str) -> Result<(), TriggerError> {
        let _changing = self.changing.lock().await;
        let trigger = self.find(bot, id)?;
        let db = self.db().await?;
        let (row, at) = (trigger.id.clone(), stamp(Timestamp::now()));
        db.call(move |conn| {
            conn.execute(
                "UPDATE triggers SET deleted_at = ?2 WHERE id = ?1",
                params![row, at],
            )
        })
        .await?;
        if let Some(stop) = &trigger.running {
            stop.cancel();
        }
        self.state.lock().triggers.retain(|t| t.id != trigger.id);
        self.wake.notify_one();
        Ok(())
    }

    pub(crate) async fn run_now(self: &Arc<Self>, bot: &str, id: &str) -> Result<(), TriggerError> {
        let trigger = self.find(bot, id)?;
        if trigger.running.is_some() || trigger.checking {
            return Err(TriggerError::Busy);
        }
        if let Some(fire) = self.check_one(id, Timestamp::now(), true).await? {
            self.launch(fire);
        }
        Ok(())
    }

    pub(crate) fn stop_run(&self, bot: &str, id: &str) -> Result<(), TriggerError> {
        if let Some(stop) = self.find(bot, id)?.running {
            stop.cancel();
        }
        Ok(())
    }
}

/// 检查结束（含出错、panic）时清掉 in-flight 标记。
struct CheckGuard<'a> {
    triggers: &'a Triggers,
    id: String,
}

impl Drop for CheckGuard<'_> {
    fn drop(&mut self) {
        if let Some(trigger) = self
            .triggers
            .state
            .lock()
            .triggers
            .iter_mut()
            .find(|t| t.id == self.id)
        {
            trigger.checking = false;
        }
    }
}

impl Server {
    pub fn start_triggers(&self) {
        self.0.triggers.start(self.shutdown_token());
    }

    pub fn has_active_triggers(&self) -> bool {
        self.0.triggers.any_active()
    }

    async fn carry_out_trigger_run(&self, fire: &TriggerFire) -> RunOutcome {
        let unstarted = |outcome, report| RunOutcome {
            outcome,
            note: None,
            report,
            log: None,
            usage: UsageTotals::default(),
        };
        let (hub, mut watch) = match self.start_routine_run(&fire.bot, fire.run.clone()).await {
            Ok(started) => started,
            Err(_) if self.is_closing() => return unstarted(RoutineOutcome::Interrupted, None),
            Err(why) => return unstarted(RoutineOutcome::Failed, Some(why)),
        };
        let ended = tokio::select! {
            ended = &mut watch.outcome => ended,
            _ = fire.stop.cancelled() => {
                let _ = hub.send(crate::hub::HubCmd::StopRun { run_id: fire.run.id.clone() }).await;
                (&mut watch.outcome).await
            }
        };
        let _ = hub.send(crate::hub::HubCmd::RunEnded).await;
        match ended {
            Ok(ended) => ended,
            Err(_) => unstarted(RoutineOutcome::Interrupted, None),
        }
    }

    pub async fn bots_triggers(&self, bot: &str) -> Result<BotTriggersResult, RpcError> {
        self.bot_exists(bot)?;
        match self.0.triggers.list(bot).await {
            Ok(result) => Ok(result),
            Err(TriggerError::Unavailable(why)) => Ok(BotTriggersResult {
                triggers: Vec::new(),
                error: Some(why),
            }),
            Err(err) => Err(err.for_client()),
        }
    }

    pub async fn bots_trigger(&self, bot: &str, id: &str) -> Result<BotTriggerResult, RpcError> {
        self.bot_exists(bot)?;
        let trigger = self
            .0
            .triggers
            .find(bot, id)
            .map_err(TriggerError::for_client)?;
        Ok(BotTriggerResult {
            trigger: trigger.detail(Timestamp::now()),
        })
    }

    pub async fn bots_trigger_create(
        &self,
        p: BotTriggerCreateParams,
    ) -> Result<BotTriggerResult, RpcError> {
        self.bot_exists(&p.bot_id)?;
        let trigger = self
            .0
            .triggers
            .create(p)
            .await
            .map_err(TriggerError::for_client)?;
        Ok(BotTriggerResult { trigger })
    }

    pub async fn bots_trigger_update(
        &self,
        p: BotTriggerUpdateParams,
    ) -> Result<BotTriggerResult, RpcError> {
        self.bot_exists(&p.bot_id)?;
        let trigger = self
            .0
            .triggers
            .update(p)
            .await
            .map_err(TriggerError::for_client)?;
        Ok(BotTriggerResult { trigger })
    }

    pub async fn bots_trigger_runs(
        &self,
        bot: &str,
        id: &str,
        limit: Option<u32>,
        before: Option<String>,
    ) -> Result<BotTriggerRunsResult, RpcError> {
        self.bot_exists(bot)?;
        self.0
            .triggers
            .find(bot, id)
            .map_err(TriggerError::for_client)?;
        let db = self
            .0
            .triggers
            .db()
            .await
            .map_err(TriggerError::for_client)?;
        let trigger = id.to_string();
        let limit = limit.unwrap_or(RUNS_PAGE);
        let runs = db
            .call(move |conn| read_runs(conn, &trigger, before.as_deref(), limit))
            .await
            .map_err(|err| errors::triggers_unavailable(err.to_string()))?;
        Ok(BotTriggerRunsResult { runs })
    }

    pub async fn bots_trigger_run(
        &self,
        bot: &str,
        id: &str,
        run: String,
    ) -> Result<BotTriggerRunResult, RpcError> {
        self.bot_exists(bot)?;
        let db = self
            .0
            .triggers
            .db()
            .await
            .map_err(TriggerError::for_client)?;
        let found = {
            let (run, trigger, bot) = (run.clone(), id.to_string(), bot.to_string());
            db.call(move |conn| {
                let sql = format!(
                    "SELECT {RUN_COLUMNS}, (SELECT name FROM triggers WHERE id = ?2) AS trigger_name, \
                     (SELECT deleted_at FROM triggers WHERE id = ?2) AS trigger_deleted \
                     FROM trigger_runs WHERE id = ?1 AND trigger_id = ?2 AND bot_id = ?3"
                );
                conn.query_row(&sql, params![run, trigger, bot], |row| {
                    let trigger_name: Option<String> = row.get("trigger_name")?;
                    let deleted: Option<String> = row.get("trigger_deleted")?;
                    Ok((run_from(row)?, row.get::<_, Option<String>>("log")?, trigger_name.unwrap_or_default(), deleted.is_some()))
                })
                .optional()
            })
            .await
            .map_err(|err| errors::triggers_unavailable(err.to_string()))?
        };
        let Some((info, log, trigger_name, trigger_deleted)) = found else {
            return Err(errors::trigger_not_found(&run));
        };
        let home = self.0.home.clone();
        let transcript = match log {
            Some(log) => tokio::task::spawn_blocking(move || {
                let store = JsonlStore::new(home.sessions_dir());
                her_core::routine::run_transcript(&store, std::path::Path::new(&log))
            })
            .await
            .map_err(|err| RpcError::internal(err.to_string()))?,
            None => Vec::new(),
        };
        Ok(BotTriggerRunResult {
            run: info,
            trigger_name,
            trigger_deleted,
            transcript,
        })
    }

    pub async fn bots_trigger_set_enabled(
        &self,
        bot: &str,
        id: &str,
        enabled: bool,
    ) -> Result<(), RpcError> {
        self.bot_exists(bot)?;
        self.0
            .triggers
            .set_enabled(bot, id, enabled)
            .await
            .map_err(TriggerError::for_client)
    }

    pub async fn bots_trigger_run_now(&self, bot: &str, id: &str) -> Result<(), RpcError> {
        self.bot_exists(bot)?;
        self.0
            .triggers
            .run_now(bot, id)
            .await
            .map_err(TriggerError::for_client)
    }

    pub async fn bots_trigger_stop(&self, bot: &str, id: &str) -> Result<(), RpcError> {
        self.bot_exists(bot)?;
        self.0
            .triggers
            .stop_run(bot, id)
            .map_err(TriggerError::for_client)
    }

    pub async fn bots_trigger_delete(&self, bot: &str, id: &str) -> Result<(), RpcError> {
        self.bot_exists(bot)?;
        self.0
            .triggers
            .delete(bot, id)
            .await
            .map_err(TriggerError::for_client)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::routines::Routines;
    use her_protocol::bot::TriggerMode as ProtoMode;
    use std::time::Duration;

    async fn env(dir: &tempfile::TempDir) -> (Arc<Routines>, Arc<Triggers>) {
        let home = HerHome::new(dir.path().join("home"));
        home.ensure().unwrap();
        let bots = Arc::new(Registry::new(home.clone()));
        bots.add_for_test("b1");
        let routines = Routines::new(home.clone(), bots.clone());
        routines.ready_for_test().await;
        let triggers = Triggers::new(home, bots, routines.clone());
        triggers.state.lock().loaded = true;
        (routines, triggers)
    }

    fn spec(script: &str, interval: u64, mode: ProtoMode, retries: u32) -> BotTriggerCreateParams {
        BotTriggerCreateParams {
            bot_id: "b1".into(),
            name: "磁盘".into(),
            prompt: "磁盘满了就告诉我。".into(),
            script: script.into(),
            interval_secs: interval,
            mode,
            retries,
        }
    }

    async fn fired(triggers: &Triggers) -> i64 {
        triggers
            .db()
            .await
            .unwrap()
            .call(|conn| {
                conn.query_row(
                    "SELECT COUNT(*) FROM trigger_runs WHERE outcome IS NULL OR outcome = 'quiet'",
                    [],
                    |row| row.get(0),
                )
            })
            .await
            .unwrap()
    }

    async fn failed(triggers: &Triggers) -> i64 {
        triggers
            .db()
            .await
            .unwrap()
            .call(|conn| {
                conn.query_row(
                    "SELECT COUNT(*) FROM trigger_runs WHERE outcome = 'failed'",
                    [],
                    |row| row.get(0),
                )
            })
            .await
            .unwrap()
    }

    async fn settle(triggers: &Arc<Triggers>, fires: Vec<TriggerFire>) {
        for fire in fires {
            triggers.launch(fire);
        }
        wait_runs(triggers).await;
    }

    async fn wait_runs(triggers: &Triggers) {
        for _ in 0..50 {
            let open: i64 = triggers
                .db()
                .await
                .unwrap()
                .call(|conn| {
                    conn.query_row(
                        "SELECT COUNT(*) FROM trigger_runs WHERE outcome IS NULL",
                        [],
                        |row| row.get(0),
                    )
                })
                .await
                .unwrap();
            let busy = triggers
                .state
                .lock()
                .triggers
                .iter()
                .any(|t| t.running.is_some());
            if open == 0 && !busy {
                return;
            }
            tokio::time::sleep(Duration::from_millis(20)).await;
        }
    }

    #[tokio::test]
    async fn interval_must_pass_before_the_next_check() {
        let dir = tempfile::tempdir().unwrap();
        let (_routines, triggers) = env(&dir).await;
        triggers
            .create(spec("exit 1", 30, ProtoMode::Direct, 0))
            .await
            .unwrap();
        // 创建时 last_check = now，未到间隔不跑。
        assert!(triggers.poll_at(Timestamp::now()).await.is_empty());
        let later = Timestamp::now()
            .checked_add(SignedDuration::from_secs(30))
            .unwrap();
        assert!(
            triggers.poll_at(later).await.is_empty(),
            "exit 1 is unmatched"
        );
        let id = triggers.state.lock().triggers[0].id.clone();
        let last = triggers.find("b1", &id).unwrap().last_check.unwrap();
        assert!(
            last >= later || last.duration_since(later).unsigned_abs() < Duration::from_secs(2)
        );
    }

    #[tokio::test]
    async fn direct_mode_fires_every_time_the_script_matches() {
        let dir = tempfile::tempdir().unwrap();
        let (_routines, triggers) = env(&dir).await;
        let created = triggers
            .create(spec("echo hit; exit 0", 5, ProtoMode::Direct, 0))
            .await
            .unwrap();
        let t1 = Timestamp::now()
            .checked_add(SignedDuration::from_secs(5))
            .unwrap();
        let fires = triggers.poll_at(t1).await;
        assert_eq!(fires.len(), 1);
        assert!(fires[0].run.prompt.contains("hit"));
        settle(&triggers, fires).await;
        let t2 = t1.checked_add(SignedDuration::from_secs(5)).unwrap();
        let fires = triggers.poll_at(t2).await;
        assert_eq!(
            fires.len(),
            1,
            "direct mode fires again while still matched"
        );
        settle(&triggers, fires).await;
        assert!(fired(&triggers).await >= 2);
        let _ = created;
    }

    #[tokio::test]
    async fn edge_mode_fires_on_transition_only() {
        let dir = tempfile::tempdir().unwrap();
        let home_flag = dir.path().join("flag");
        std::fs::write(&home_flag, b"0").unwrap();
        let (_routines, triggers) = env(&dir).await;
        let script = format!("test \"$(cat {})\" = 1", home_flag.display());
        triggers
            .create(spec(&script, 5, ProtoMode::Edge, 0))
            .await
            .unwrap();
        let mut now = Timestamp::now();
        now = now.checked_add(SignedDuration::from_secs(5)).unwrap();
        assert!(triggers.poll_at(now).await.is_empty(), "still unmatched");
        std::fs::write(&home_flag, b"1").unwrap();
        now = now.checked_add(SignedDuration::from_secs(5)).unwrap();
        let fires = triggers.poll_at(now).await;
        assert_eq!(fires.len(), 1, "unmatched -> matched");
        settle(&triggers, fires).await;
        now = now.checked_add(SignedDuration::from_secs(5)).unwrap();
        assert!(
            triggers.poll_at(now).await.is_empty(),
            "stays matched: no second fire"
        );
        std::fs::write(&home_flag, b"0").unwrap();
        now = now.checked_add(SignedDuration::from_secs(5)).unwrap();
        assert!(triggers.poll_at(now).await.is_empty(), "reset");
        std::fs::write(&home_flag, b"1").unwrap();
        now = now.checked_add(SignedDuration::from_secs(5)).unwrap();
        let fires = triggers.poll_at(now).await;
        assert_eq!(fires.len(), 1, "fires again after reset");
        settle(&triggers, fires).await;
    }

    #[tokio::test]
    async fn script_errors_retry_then_succeed_or_fail() {
        let dir = tempfile::tempdir().unwrap();
        let counter = dir.path().join("n");
        std::fs::write(&counter, b"0").unwrap();
        let (_routines, triggers) = env(&dir).await;
        // 前两次 exit 2，第三次成功。retries=2 应救回来并开火。
        let script = format!(
            "n=$(cat {0}); n=$((n+1)); echo $n > {0}; if [ $n -lt 3 ]; then exit 2; fi; echo recovered; exit 0",
            counter.display()
        );
        triggers
            .create(spec(&script, 5, ProtoMode::Direct, 2))
            .await
            .unwrap();
        let now = Timestamp::now()
            .checked_add(SignedDuration::from_secs(5))
            .unwrap();
        let fires = triggers.poll_at(now).await;
        assert_eq!(fires.len(), 1);
        assert!(fires[0].run.prompt.contains("recovered"));
        settle(&triggers, fires).await;
        assert_eq!(failed(&triggers).await, 0);

        std::fs::write(&counter, b"0").unwrap();
        let always = format!(
            "n=$(cat {0}); n=$((n+1)); echo $n > {0}; exit 2",
            counter.display()
        );
        let created = triggers
            .create(spec(&always, 5, ProtoMode::Direct, 2))
            .await
            .unwrap();
        let now = Timestamp::now()
            .checked_add(SignedDuration::from_secs(5))
            .unwrap();
        assert!(triggers.poll_at(now).await.is_empty());
        assert_eq!(failed(&triggers).await, 1);
        let n: i32 = std::fs::read_to_string(&counter)
            .unwrap()
            .trim()
            .parse()
            .unwrap();
        assert_eq!(n, 3, "first try plus 2 retries");
        let _ = created;
    }

    #[tokio::test]
    async fn zero_retries_does_not_retry() {
        let dir = tempfile::tempdir().unwrap();
        let counter = dir.path().join("n");
        std::fs::write(&counter, b"0").unwrap();
        let (_routines, triggers) = env(&dir).await;
        let script = format!(
            "n=$(cat {0}); n=$((n+1)); echo $n > {0}; exit 2",
            counter.display()
        );
        triggers
            .create(spec(&script, 5, ProtoMode::Direct, 0))
            .await
            .unwrap();
        let now = Timestamp::now()
            .checked_add(SignedDuration::from_secs(5))
            .unwrap();
        assert!(triggers.poll_at(now).await.is_empty());
        let n: i32 = std::fs::read_to_string(&counter)
            .unwrap()
            .trim()
            .parse()
            .unwrap();
        assert_eq!(n, 1);
        assert_eq!(failed(&triggers).await, 1);
    }

    #[tokio::test]
    async fn creating_a_trigger_does_not_touch_routines() {
        let dir = tempfile::tempdir().unwrap();
        let (routines, triggers) = env(&dir).await;
        triggers
            .create(spec("exit 1", 60, ProtoMode::Edge, 2))
            .await
            .unwrap();
        assert_eq!(
            routines.listing_of("b1").as_deref(),
            Some("your routines: none")
        );
        assert!(triggers.any_active());
        let listed = triggers.list("b1").await.unwrap();
        assert_eq!(listed.triggers.len(), 1);
        assert!(listed.triggers[0].when.contains("every 1m"));
    }

    #[tokio::test]
    async fn run_now_is_busy_while_a_scheduled_check_is_in_flight() {
        let dir = tempfile::tempdir().unwrap();
        let started = dir.path().join("started");
        let script = format!(
            "echo start >> {0}; sleep 2; echo end >> {0}; exit 1",
            started.display()
        );
        let (_routines, triggers) = env(&dir).await;
        triggers
            .create(spec(&script, 5, ProtoMode::Edge, 0))
            .await
            .unwrap();
        let id = triggers.state.lock().triggers[0].id.clone();
        let later = Timestamp::now()
            .checked_add(SignedDuration::from_secs(5))
            .unwrap();
        let poll = {
            let triggers = triggers.clone();
            tokio::spawn(async move { triggers.poll_at(later).await })
        };
        for _ in 0..100 {
            if started.exists() {
                break;
            }
            tokio::time::sleep(Duration::from_millis(20)).await;
        }
        assert!(started.exists(), "scheduled check did not start");
        let busy = triggers.run_now("b1", &id).await;
        assert_eq!(busy, Err(TriggerError::Busy));
        poll.await.unwrap();
        let log = std::fs::read_to_string(&started).unwrap();
        assert_eq!(
            log.matches("start").count(),
            1,
            "overlapping check ran twice: {log}"
        );
        assert!(!triggers.state.lock().triggers[0].checking);
    }

    #[tokio::test]
    async fn trigger_update_during_check_keeps_the_new_script() {
        let dir = tempfile::tempdir().unwrap();
        let started = dir.path().join("started");
        let script = format!(
            "echo start >> {0}; sleep 2; echo old; exit 1",
            started.display()
        );
        let (_routines, triggers) = env(&dir).await;
        let created = triggers
            .create(spec(&script, 5, ProtoMode::Direct, 0))
            .await
            .unwrap();
        let later = Timestamp::now()
            .checked_add(SignedDuration::from_secs(5))
            .unwrap();
        let poll = {
            let triggers = triggers.clone();
            tokio::spawn(async move { triggers.poll_at(later).await })
        };
        for _ in 0..100 {
            if started.exists() {
                break;
            }
            tokio::time::sleep(Duration::from_millis(20)).await;
        }
        assert!(started.exists(), "check did not start");
        triggers
            .update(BotTriggerUpdateParams {
                bot_id: "b1".into(),
                trigger_id: created.summary.id.clone(),
                name: Some("新名字".into()),
                prompt: Some("新提示".into()),
                script: Some("echo fresh; exit 1".into()),
                interval_secs: Some(15),
                mode: Some(ProtoMode::Edge),
                retries: Some(1),
            })
            .await
            .unwrap();
        poll.await.unwrap();
        let kept = triggers.find("b1", &created.summary.id).unwrap();
        assert_eq!(kept.script, "echo fresh; exit 1");
        assert_eq!(kept.name, "新名字");
        assert_eq!(kept.prompt, "新提示");
        assert_eq!(kept.interval_secs, 15);
        assert_eq!(kept.mode, TriggerMode::Edge);
        assert_eq!(kept.retries, 1);
        let next = later.checked_add(SignedDuration::from_secs(15)).unwrap();
        assert!(triggers.poll_at(next).await.is_empty());
        let kept = triggers.find("b1", &created.summary.id).unwrap();
        assert_eq!(kept.last_output.as_deref(), Some("fresh"));
    }
}
